package main

import (
	"context"
	"fmt"
	"log"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/kyree/darkweb-intel-pipeline/internal/config"
)

func main() {
	log.Println("=== ClickHouse Funnel Stats ===")

	clickhouseDSN, err := config.GetRequiredEnv("CLICKHOUSE_DSN")
	if err != nil {
		log.Fatal(err)
	}
	iocTable := config.GetEnv("CLICKHOUSE_IOC_TABLE", "hard_iocs")
	llmTable := config.GetEnv("CLICKHOUSE_LLM_TABLE", "llm_extracted")

	opts, err := clickhouse.ParseDSN(clickhouseDSN)
	if err != nil {
		log.Fatalf("parse dsn: %v", err)
	}

	conn, err := clickhouse.Open(opts)
	if err != nil {
		log.Fatalf("open: %v", err)
	}
	defer conn.Close()

	ctx := context.Background()

	var hardRows, hardURLs, hardShouldRows, hardShouldURLs uint64
	var hardMin, hardMax string
	err = conn.QueryRow(ctx, fmt.Sprintf(`
SELECT
  count(),
  uniqExact(url),
  countIf(should_run_llm = 1),
  uniqExactIf(url, should_run_llm = 1),
  toString(min(extracted_at)),
  toString(max(extracted_at))
FROM %s
`, iocTable)).Scan(&hardRows, &hardURLs, &hardShouldRows, &hardShouldURLs, &hardMin, &hardMax)
	if err != nil {
		log.Fatalf("%s aggregate: %v", iocTable, err)
	}

	var llmRows, llmURLs uint64
	var llmMin, llmMax string
	err = conn.QueryRow(ctx, fmt.Sprintf(`
SELECT
  count(),
  uniqExact(url),
  toString(min(extracted_at)),
  toString(max(extracted_at))
FROM %s
`, llmTable)).Scan(&llmRows, &llmURLs, &llmMin, &llmMax)
	if err != nil {
		log.Fatalf("%s aggregate: %v", llmTable, err)
	}

	var matchedShouldURLs uint64
	err = conn.QueryRow(ctx, fmt.Sprintf(`
SELECT count()
FROM
  (SELECT DISTINCT url FROM %s WHERE should_run_llm = 1) hs
INNER JOIN
  (SELECT DISTINCT url FROM %s) lu
USING (url)
`, iocTable, llmTable)).Scan(&matchedShouldURLs)
	if err != nil {
		log.Fatalf("matched should->llm urls: %v", err)
	}

	rows, err := conn.Query(ctx, fmt.Sprintf(`
SELECT
  toDate(extracted_at) AS d,
  count() AS hard_rows,
  countIf(should_run_llm = 1) AS hard_should_rows,
  uniqExact(url) AS hard_urls,
  uniqExactIf(url, should_run_llm = 1) AS hard_should_urls
FROM %s
WHERE extracted_at >= now() - INTERVAL 2 DAY
GROUP BY d
ORDER BY d
`, iocTable))
	if err != nil {
		log.Fatalf("hard daily query: %v", err)
	}
	defer rows.Close()

	type hardDay struct {
		D              string
		HardRows       uint64
		HardShouldRows uint64
		HardURLs       uint64
		HardShouldURLs uint64
	}
	hardDays := make([]hardDay, 0)
	for rows.Next() {
		var h hardDay
		if err := rows.Scan(&h.D, &h.HardRows, &h.HardShouldRows, &h.HardURLs, &h.HardShouldURLs); err != nil {
			log.Fatalf("scan hard daily: %v", err)
		}
		hardDays = append(hardDays, h)
	}

	rows2, err := conn.Query(ctx, fmt.Sprintf(`
SELECT
  toDate(extracted_at) AS d,
  count() AS llm_rows,
  uniqExact(url) AS llm_urls
FROM %s
WHERE extracted_at >= now() - INTERVAL 2 DAY
GROUP BY d
ORDER BY d
`, llmTable))
	if err != nil {
		log.Fatalf("llm daily query: %v", err)
	}
	defer rows2.Close()

	type llmDay struct {
		D       string
		LlmRows uint64
		LlmURLs uint64
	}
	llmDays := make([]llmDay, 0)
	for rows2.Next() {
		var l llmDay
		if err := rows2.Scan(&l.D, &l.LlmRows, &l.LlmURLs); err != nil {
			log.Fatalf("scan llm daily: %v", err)
		}
		llmDays = append(llmDays, l)
	}

	fmt.Println("=== FUNNEL TOTALS ===")
	fmt.Printf("%s rows: %d\n", iocTable, hardRows)
	fmt.Printf("%s distinct urls: %d\n", iocTable, hardURLs)
	fmt.Printf("%s should_run_llm rows: %d\n", iocTable, hardShouldRows)
	fmt.Printf("%s should_run_llm distinct urls: %d\n", iocTable, hardShouldURLs)
	fmt.Printf("%s time range: %s -> %s\n", iocTable, hardMin, hardMax)
	fmt.Println()
	fmt.Printf("%s rows: %d\n", llmTable, llmRows)
	fmt.Printf("%s distinct urls: %d\n", llmTable, llmURLs)
	fmt.Printf("%s time range: %s -> %s\n", llmTable, llmMin, llmMax)
	fmt.Println()
	fmt.Printf("should_run_llm URLs that actually appear in %s: %d\n", llmTable, matchedShouldURLs)
	if hardShouldURLs > 0 {
		fmt.Printf("should_run_llm URL success ratio: %.2f%%\n", float64(matchedShouldURLs)*100.0/float64(hardShouldURLs))
	}

	fmt.Printf("\n=== LAST 2 DAYS: %s ===\n", iocTable)
	for _, h := range hardDays {
		fmt.Printf("%s hard_rows=%d hard_urls=%d should_rows=%d should_urls=%d\n", h.D, h.HardRows, h.HardURLs, h.HardShouldRows, h.HardShouldURLs)
	}

	fmt.Printf("\n=== LAST 2 DAYS: %s ===\n", llmTable)
	for _, l := range llmDays {
		fmt.Printf("%s llm_rows=%d llm_urls=%d\n", l.D, l.LlmRows, l.LlmURLs)
	}
}
