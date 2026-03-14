// clean-telegram-iocs is a one-shot migration that re-applies the current
// Telegram handle filtering rules to every row in hard_iocs and patches any
// row whose telegram column changes.
//
// Usage:
//
//	CLICKHOUSE_DSN=... ./clean-telegram-iocs [--dry-run] [--batch-size 500] [--workers 8]
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"

	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
)

// ── Telegram filtering rules (mirrors internal/extractor/regex.go) ────────────

// Must start with a letter, only [a-zA-Z0-9_] allowed, length 5-32.
var telegramRe = regexp.MustCompile(`^@[a-zA-Z][a-zA-Z0-9_]{4,31}$`)

// Email pattern used to strip emails before matching (same as extractor).
var emailRe = regexp.MustCompile(`\b[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}\b`)

// Known email-provider names and other domain-like tokens that are NOT handles.
var telegramBlacklist = map[string]bool{
	"@gmail":      true,
	"@yahoo":      true,
	"@hotmail":    true,
	"@outlook":    true,
	"@proton":     true,
	"@protonmail": true,
	"@tutanota":   true,
	"@yandex":     true,
	"@mail2tor":   true,
	"@tormail":    true,
	"@onionmail":  true,
	"@keemail":    true,
	"@email":      true,
	"@example":    true,
	"@icloud":     true,
	"@fastmail":   true,
	"@riseup":     true,
	"@disroot":    true,
	"@guerrilla":  true,
	"@cock":       true,
	"@airmail":    true,
	"@mailfence":  true,
	"@posteo":     true,
	"@zohomail":   true,
	"@skiff":      true,
}

// filterHandles applies the same rules as ExtractHardIndicators to an already-
// extracted list of handles and returns the cleaned subset.
func filterHandles(handles []string) []string {
	out := make([]string, 0, len(handles))
	for _, h := range handles {
		lower := strings.ToLower(h)
		if telegramBlacklist[lower] {
			continue
		}
		if !telegramRe.MatchString(h) {
			continue
		}
		out = append(out, h)
	}
	return out
}

// ── DB row ────────────────────────────────────────────────────────────────────

type iocRow struct {
	URL      string `ch:"url"`
	Telegram string `ch:"telegram"`
}

// ── Stats ─────────────────────────────────────────────────────────────────────

type Stats struct {
	Total   atomic.Int64
	Changed atomic.Int64
	Patched atomic.Int64
	Errors  atomic.Int64
}

// ── Main ──────────────────────────────────────────────────────────────────────

func main() {
	log.Println("=== Telegram IOC Cleanup Migration ===")

	dryRun := flag.Bool("dry-run", false, "Report changes without writing to the database")
	batchSize := flag.Int("batch-size", 500, "Number of ALTER TABLE UPDATE statements per batch flush")
	workers := flag.Int("workers", 8, "Parallel workers for filtering")
	flag.Parse()

	dsn, err := config.GetRequiredEnv("CLICKHOUSE_DSN")
	if err != nil {
		log.Fatal(err)
	}

	log.Println("Connecting to ClickHouse...")
	store, err := rawstore.NewClickHouseStore(dsn)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer store.Close()
	log.Println("✓ Connected")

	ctx := context.Background()

	// Fetch only rows that actually have handles stored.
	log.Println("Fetching hard_iocs rows with non-empty telegram fields...")
	var rows []iocRow
	if err := store.Select(ctx, &rows,
		`SELECT url, telegram FROM hard_iocs
		 WHERE telegram != '[]' AND telegram != '' AND telegram != 'null'`); err != nil {
		log.Fatalf("select: %v", err)
	}
	log.Printf("✓ %d rows to inspect", len(rows))

	if len(rows) == 0 {
		log.Println("Nothing to do.")
		return
	}

	if *dryRun {
		log.Println("⚠  DRY RUN - no writes will be made")
	}

	// Worker pipeline: fan-out rows, fan-in (url, newTelegram) pairs that differ.
	type patch struct {
		url      string
		newValue string // JSON
	}

	rowCh := make(chan iocRow, *workers*4)
	patchCh := make(chan patch, *workers*4)
	stats := &Stats{}

	var workerWg sync.WaitGroup
	for i := 0; i < *workers; i++ {
		workerWg.Add(1)
		go func() {
			defer workerWg.Done()
			for row := range rowCh {
				stats.Total.Add(1)

				var handles []string
				if err := json.Unmarshal([]byte(row.Telegram), &handles); err != nil {
					// Unparseable - treat as empty (corrupted entry).
					handles = nil
				}

				cleaned := filterHandles(handles)

				// Compare JSON representations so we only patch when something actually changed.
				cleanedJSON, _ := json.Marshal(cleaned)
				if string(cleanedJSON) == row.Telegram {
					continue // unchanged
				}

				stats.Changed.Add(1)
				patchCh <- patch{url: row.URL, newValue: string(cleanedJSON)}
			}
		}()
	}

	// Close patchCh after all workers finish.
	go func() {
		workerWg.Wait()
		close(patchCh)
	}()

	// Feed rows into worker pool.
	go func() {
		for _, r := range rows {
			rowCh <- r
		}
		close(rowCh)
	}()

	// Collect patches and flush in batches.
	start := time.Now()
	batch := make([]patch, 0, *batchSize)

	flushBatch := func(b []patch) {
		if len(b) == 0 || *dryRun {
			if *dryRun {
				for _, p := range b {
					log.Printf("[dry-run] would patch url=%s  new_telegram=%s", p.url, p.newValue)
				}
			}
			return
		}

		// Build a single ALTER TABLE … UPDATE using a CASE expression for efficiency.
		// ClickHouse mutations are asynchronous but batching them as one statement
		// is much faster than issuing one mutation per row.
		var sb strings.Builder
		sb.WriteString("ALTER TABLE hard_iocs UPDATE telegram = CASE url ")
		urls := make([]string, 0, len(b))
		for _, p := range b {
			// Escape single quotes in the JSON value (handles are alphanumeric so
			// this is just a safety measure).
			escaped := strings.ReplaceAll(p.newValue, "'", "\\'")
			fmt.Fprintf(&sb, "WHEN '%s' THEN '%s' ", strings.ReplaceAll(p.url, "'", "\\'"), escaped)
			urls = append(urls, p.url)
		}
		sb.WriteString("ELSE telegram END WHERE url IN (")
		for i, u := range urls {
			if i > 0 {
				sb.WriteString(", ")
			}
			fmt.Fprintf(&sb, "'%s'", strings.ReplaceAll(u, "'", "\\'"))
		}
		sb.WriteString(")")

		mutCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
		defer cancel()
		if err := store.Exec(mutCtx, sb.String()); err != nil {
			log.Printf("⚠  mutation error (batch of %d): %v", len(b), err)
			stats.Errors.Add(int64(len(b)))
			return
		}
		stats.Patched.Add(int64(len(b)))
	}

	for p := range patchCh {
		batch = append(batch, p)
		if len(batch) >= *batchSize {
			flushBatch(batch)
			batch = batch[:0]
		}
	}
	flushBatch(batch) // flush remainder

	elapsed := time.Since(start)
	log.Println(strings.Repeat("=", 55))
	log.Printf("Total rows inspected : %d", stats.Total.Load())
	log.Printf("Rows needing a patch : %d", stats.Changed.Load())
	if *dryRun {
		log.Printf("Rows patched (dry-run): 0  (would patch %d)", stats.Changed.Load())
	} else {
		log.Printf("Rows patched         : %d", stats.Patched.Load())
		log.Printf("Patch errors         : %d", stats.Errors.Load())
	}
	log.Printf("Elapsed              : %v", elapsed.Round(time.Millisecond))
	log.Println(strings.Repeat("=", 55))

	if !*dryRun && stats.Patched.Load() > 0 {
		log.Println("ClickHouse mutations are asynchronous. To finalize immediately run:")
		log.Println("  OPTIMIZE TABLE hard_iocs FINAL;")
	}
}
