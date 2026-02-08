package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"strings"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/extractor"
	"github.com/kyree/darkweb-intel-pipeline/internal/intelligence"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
)

// Extractor Worker: Pulls markdown from raw table, extracts HardIOCs, triggers LLM if needed

// HardIOCRecord represents hard indicators saved to ClickHouse
type HardIOCRecord struct {
	URL             string    `ch:"url"`
	ExtractedAt     time.Time `ch:"extracted_at"`
	CryptoWallets   string    `ch:"crypto_wallets"` // JSON array
	Emails          string    `ch:"emails"`         // JSON array
	OnionLinks      string    `ch:"onion_links"`    // JSON array
	Telegram        string    `ch:"telegram"`       // JSON array
	IPAddresses     string    `ch:"ip_addresses"`   // JSON array
	TotalIndicators int       `ch:"total_indicators"`
	ShouldRunLLM    bool      `ch:"should_run_llm"` // Whether LLM was triggered

	// Density-based scoring fields
	ThreatScore         uint16            `ch:"threat_score"`
	CriticalThreatScore uint16            `ch:"critical_threat_score"`
	HighInterestScore   uint16            `ch:"high_interest_score"`
	CommerceScore       uint16            `ch:"commerce_score"`
	IOCScore            uint16            `ch:"ioc_score"`
	MatchedKeywords     []string          `ch:"matched_keywords"`
	KeywordOccurrences  map[string]uint32 `ch:"keyword_occurrences"`
}

func main() {
	log.Println("=== Extractor Worker (HardIOC Extraction) ===")

	// Create context with cancellation for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	redisURL := config.GetEnv("REDIS_URL", "redis://localhost:6379")
	clickhouseDSN := os.Getenv("CLICKHOUSE_DSN")
	if clickhouseDSN == "" {
		log.Fatal("CLICKHOUSE_DSN environment variable is required")
	}
	rawTable := config.GetEnv("CLICKHOUSE_RAW_TABLE", "raw")
	iocTable := config.GetEnv("CLICKHOUSE_IOC_TABLE", "hard_iocs")

	// Connect to Redis
	queueClient, err := queue.NewClient(redisURL)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()

	// Connect to ClickHouse
	store, err := rawstore.NewClickHouseStore(clickhouseDSN)
	if err != nil {
		log.Fatalf("Failed to connect to ClickHouse: %v", err)
	}
	defer store.Close()

	// Ensure HardIOC table exists
	log.Printf("Ensuring ClickHouse table '%s' exists...", iocTable)
	tableCtx, tableCancel := context.WithTimeout(ctx, 30*time.Second)
	if err := ensureHardIOCTable(tableCtx, store, iocTable); err != nil {
		tableCancel()
		log.Fatalf("Failed to ensure table '%s' exists: %v", iocTable, err)
	}
	tableCancel()
	log.Printf("✓ Table '%s' ready", iocTable)

	// Fetch seeder keywords from Redis for threat detection
	redisClient := queueClient.GetRedisClient()
	seederKeywords, err := redisClient.SMembers(ctx, "seeder:keywords").Result()
	if err != nil {
		log.Printf("Warning: Failed to fetch seeder keywords: %v (using defaults only)", err)
		seederKeywords = []string{}
	}
	log.Printf("Loaded %d seeder keywords for threat detection: %v", len(seederKeywords), seederKeywords)

	log.Println("Worker ready. Waiting for URLs to extract...")

	processedCount := 0
	batchSize := 10
	batchTimeout := 30 * time.Second
	var batchRows []HardIOCRecord
	lastBatchTime := time.Now()

	// Flush batch helper
	flushBatch := func() {
		if len(batchRows) == 0 {
			return
		}

		log.Printf("Flushing batch: %d HardIOC records", len(batchRows))

		insertCtx, insertCancel := context.WithTimeout(ctx, 30*time.Second)
		startTime := time.Now()
		err := store.InsertBatch(insertCtx, iocTable, batchRows)
		duration := time.Since(startTime)
		insertCancel()

		if err != nil {
			log.Printf("  Error: Failed to insert batch into ClickHouse after %v: %v", duration, err)
		} else {
			log.Printf("  ✓ Saved batch of %d HardIOC records to DB table '%s' in %v",
				len(batchRows), iocTable, duration)
		}

		batchRows = nil
		lastBatchTime = time.Now()
	}

	// Main worker loop
	for {
		// Check and move items ready for retry back to main queue
		movedCount, err := queueClient.PopRetryReady(queue.RetryFilesToExtract, queue.QueueFilesToExtract)
		if err != nil {
			log.Printf("Error checking retry queue: %v", err)
		}
		if movedCount > 0 {
			log.Printf("Moved %d items from retry queue to main queue", movedCount)
		}

		// Check if batch timeout exceeded
		if len(batchRows) > 0 && time.Since(lastBatchTime) > batchTimeout {
			log.Printf("Batch timeout reached, flushing %d items", len(batchRows))
			flushBatch()
		}

		// Pop URL from extract queue
		var jobData struct {
			URL string `json:"url"`
		}

		found, err := queueClient.PopJSON(queue.QueueFilesToExtract, 2*time.Second, &jobData)
		if err != nil {
			log.Printf("Error popping from queue: %v", err)
			time.Sleep(2 * time.Second)
			continue
		}

		if !found {
			// No items in queue - flush any pending batch
			if len(batchRows) > 0 {
				log.Printf("Queue empty, flushing %d pending items", len(batchRows))
				flushBatch()
			}
			if processedCount > 0 && processedCount%10 == 0 {
				stats, _ := queueClient.GetStats()
				log.Printf("Idle. Processed: %d | Queue stats: %v", processedCount, stats)
			}
			continue
		}

		log.Printf("Extracting HardIOCs from: %s", jobData.URL)

		// Fetch markdown from ClickHouse
		readCtx, cancelRead := context.WithTimeout(ctx, 10*time.Second)
		var rawRows []rawstore.RawWebPage
		err = store.Select(readCtx, &rawRows, "SELECT * FROM "+rawTable+" WHERE url = ? LIMIT 1", jobData.URL)
		cancelRead()

		if err != nil {
			log.Printf("  Error fetching from DB: %v", err)
			// Push to retry queue instead of discarding
			_, retryErr := queueClient.PushForRetry(
				queue.RetryFilesToExtract,
				jobData,
				jobData.URL, // Use URL as key for tracking attempts
				err.Error(),
			)
			if retryErr != nil {
				log.Printf("  Error scheduling retry: %v", retryErr)
			}
			continue
		}

		if len(rawRows) == 0 {
			log.Printf("  No data found for URL: %s (might not be crawled yet)", jobData.URL)
			// Push to retry queue - data might be available later
			_, retryErr := queueClient.PushForRetry(
				queue.RetryFilesToExtract,
				jobData,
				jobData.URL, // Use URL as key for tracking attempts
				"no data found in database",
			)
			if retryErr != nil {
				log.Printf("  Error scheduling retry: %v", retryErr)
			}
			continue
		}

		// Get markdown (fallback to HTML if markdown is empty)
		content := rawRows[0].Markdown
		if content == "" {
			content = rawRows[0].Body
		}

		// Extract HardIOCs
		hardIOCs := extractor.ExtractHardIndicators(content)

		// Clear retry attempts on success
		queueClient.ClearRetryAttempts(queue.RetryFilesToExtract, jobData.URL)

		log.Printf("  ✓ Extracted %d HardIOCs: %d wallets, %d emails, %d onions, %d telegram, %d IPs",
			hardIOCs.Count(),
			len(hardIOCs.CryptoWallets), len(hardIOCs.Emails),
			len(hardIOCs.OnionLinks), len(hardIOCs.Telegram), len(hardIOCs.IPAddresses))

		// Use Intelligence Sentry for weighted decision (includes subscribed keywords)
		decision := intelligence.ShouldAnalyze(content, hardIOCs)

		// Check seeder keywords - can trigger OR boost score
		if len(seederKeywords) > 0 && containsAnyKeyword(content, seederKeywords) {
			// Seeder keyword base score (100) + IOC score
			// This is lower than Critical Threat cap (200) but ensures discovery of new terms
			seederScore := 100 + decision.IOCScore

			if !decision.ShouldAnalyze {
				// Seeder keyword triggers analysis when score was below threshold
				decision.ShouldAnalyze = true
				decision.Reason = "Seeder keyword (dynamic)"
				decision.Score = seederScore
				log.Printf("  → LLM trigger: seeder keywords (score: %d)", seederScore)
			} else if seederScore > decision.Score {
				// Seeder keyword boosts score if it would be higher than current
				oldScore := decision.Score
				decision.Score = seederScore
				decision.Reason = "Seeder keyword + " + decision.Reason
				log.Printf("  → Seeder keyword boost: %d → %d", oldScore, seederScore)
			}
		}

		if decision.ShouldAnalyze {
			log.Printf("  → Analyzing URL (Reason: %s, Score: %d)", decision.Reason, decision.Score)

			// Queue for LLM parsing with priority score
			success, err := queueClient.PushWithPriority(
				queue.QueueRawToLLM,
				queue.SetLLMQueued,
				map[string]string{"url": jobData.URL},
				jobData.URL,
				float64(decision.Score), // Higher score = higher priority
			)
			if err != nil {
				log.Printf("  Error: Failed to queue for LLM: %v", err)
			} else if success {
				log.Printf("  ✓ Queued for LLM parsing (priority: %d)", decision.Score)
			}
		} else {
			log.Printf("  - No LLM trigger (%s)", decision.Reason)
		}

		// Serialize JSON arrays for ClickHouse
		walletsJSON, _ := json.Marshal(hardIOCs.CryptoWallets)
		emailsJSON, _ := json.Marshal(hardIOCs.Emails)
		onionsJSON, _ := json.Marshal(hardIOCs.OnionLinks)
		telegramJSON, _ := json.Marshal(hardIOCs.Telegram)
		ipsJSON, _ := json.Marshal(hardIOCs.IPAddresses)

		// Create record for batch
		record := HardIOCRecord{
			URL:             jobData.URL,
			ExtractedAt:     time.Now(),
			CryptoWallets:   string(walletsJSON),
			Emails:          string(emailsJSON),
			OnionLinks:      string(onionsJSON),
			Telegram:        string(telegramJSON),
			IPAddresses:     string(ipsJSON),
			TotalIndicators: hardIOCs.Count(),
			ShouldRunLLM:    decision.ShouldAnalyze,

			// Scoring fields from Intelligence Sentry
			ThreatScore:         uint16(decision.Score),
			CriticalThreatScore: uint16(decision.CriticalThreatScore),
			HighInterestScore:   uint16(decision.HighInterestScore),
			CommerceScore:       uint16(decision.CommerceScore),
			IOCScore:            uint16(decision.IOCScore),
			MatchedKeywords:     decision.MatchedKeywords,
			KeywordOccurrences:  decision.KeywordOccurrences,
		}

		batchRows = append(batchRows, record)

		processedCount++

		// Flush batch if it reaches the batch size
		if len(batchRows) >= batchSize {
			log.Printf("Batch size reached (%d), flushing", len(batchRows))
			flushBatch()
		}
	}
}

// ensureHardIOCTable creates the hard_iocs table if it doesn't exist
func ensureHardIOCTable(ctx context.Context, store *rawstore.ClickHouseStore, tableName string) error {
	query := `
		CREATE TABLE IF NOT EXISTS ` + tableName + ` (
			url String,
			extracted_at DateTime,
			crypto_wallets String,
			emails String,
			onion_links String,
			telegram String,
			ip_addresses String,
			total_indicators UInt32,
			should_run_llm Bool,
			
			threat_score UInt16 DEFAULT 0,
			critical_threat_score UInt16 DEFAULT 0,
			high_interest_score UInt16 DEFAULT 0,
			commerce_score UInt16 DEFAULT 0,
			ioc_score UInt16 DEFAULT 0,
			matched_keywords Array(String) DEFAULT [],
			keyword_occurrences Map(String, UInt32) DEFAULT map()
		) ENGINE = MergeTree
		ORDER BY (extracted_at, url)
		SETTINGS index_granularity = 8192
	`

	conn := store.GetConn()
	if err := conn.Exec(ctx, query); err != nil {
		return err
	}

	return nil
}

// containsAnyKeyword checks if text contains any of the given keywords (case-insensitive)
func containsAnyKeyword(text string, keywords []string) bool {
	textLower := strings.ToLower(text)
	for _, keyword := range keywords {
		if strings.Contains(textLower, strings.ToLower(keyword)) {
			return true
		}
	}
	return false
}
