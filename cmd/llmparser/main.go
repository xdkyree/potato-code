package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/llmparser"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
)

func main() {
	log.Println("=== LLM Parser Worker ===")

	// Environment variables
	redisURL := config.GetEnv("REDIS_URL", "redis://localhost:6379")
	ollamaURL := config.GetEnv("OLLAMA_URL", "http://ollama:11434")
	model := config.GetEnv("OLLAMA_MODEL", "qwen3:1.7b")
	clickhouseDSN := os.Getenv("CLICKHOUSE_DSN")
	if clickhouseDSN == "" {
		log.Fatal("CLICKHOUSE_DSN environment variable is required")
	}
	tableName := config.GetEnv("CLICKHOUSE_LLM_TABLE", "llm_extracted")

	// Connect to Redis
	queueClient, err := queue.NewClient(redisURL)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()

	// Create LLM service
	llmService := llmparser.NewService(ollamaURL, model)
	log.Printf("Using Ollama at %s with model: %s", ollamaURL, model)

	// Connect to ClickHouse
	store, err := llmparser.NewStore(clickhouseDSN)
	if err != nil {
		log.Fatalf("Failed to connect to ClickHouse: %v", err)
	}
	defer store.Close()

	// Ensure table exists
	ctx := context.Background()
	if err := store.EnsureTable(ctx, tableName); err != nil {
		log.Fatalf("Failed to create table: %v", err)
	}
	log.Printf("Using ClickHouse table: %s", tableName)

	// Create raw store to fetch HTML from ClickHouse
	rawStore, err := rawstore.NewClickHouseStore(clickhouseDSN)
	if err != nil {
		log.Fatalf("Failed to create raw store: %v", err)
	}
	defer rawStore.Close()

	log.Println("Worker ready. Waiting for URLs to process...")

	processedCount := 0
	batchSize := 10
	batchTimeout := 30 * time.Second
	var batch []llmparser.LLMExtracted
	lastBatchTime := time.Now()

	// Flush batch helper
	flushBatch := func() {
		if len(batch) == 0 {
			return
		}
		
		insertCtx, insertCancel := context.WithTimeout(ctx, 30*time.Second)
		err := store.InsertBatch(insertCtx, tableName, batch)
		insertCancel()

		if err != nil {
			log.Printf("  Error storing batch in DB: %v", err)
		} else {
			log.Printf("  ✓ Saved %d records to %s", len(batch), tableName)
			processedCount += len(batch)
		}
		
		batch = nil
		lastBatchTime = time.Now()
	}

	// Main worker loop
	for {
		// Check if batch timeout exceeded
		if len(batch) > 0 && time.Since(lastBatchTime) > batchTimeout {
			log.Printf("Batch timeout reached, flushing %d items", len(batch))
			flushBatch()
		}

		// Pop URL from LLM queue with shorter timeout to check batch more frequently
		var job struct {
			URL string `json:"url"`
		}

		found, err := queueClient.PopJSON(queue.QueueRawToLLM, 2*time.Second, &job)
		if err != nil {
			log.Printf("Error popping from queue: %v", err)
			time.Sleep(2 * time.Second)
			continue
		}

		if !found {
			// No items in queue - flush any pending batch
			if len(batch) > 0 {
				log.Printf("Queue empty, flushing %d pending items", len(batch))
				flushBatch()
			}
			if processedCount > 0 && processedCount%10 == 0 {
				log.Printf("Idle. Processed: %d", processedCount)
			}
			continue
		}

		log.Printf("Processing: %s", job.URL)

		// Check if already processed
		alreadyProcessed, err := queueClient.IsInSet(queue.SetLLMProcessed, job.URL)
		if err != nil {
			log.Printf("  Error checking processed set: %v", err)
			continue
		}
		if alreadyProcessed {
			log.Printf("  Already processed, skipping")
			continue
		}

		// Fetch raw HTML from ClickHouse
		rawHTML, err := rawStore.GetByURL(ctx, "raw", job.URL)
		if err != nil {
			log.Printf("  Error fetching from DB: %v", err)
			continue
		}

		if rawHTML == "" {
			log.Printf("  No HTML found in DB, skipping")
			continue
		}

		// Parse with LLM using ParseBatch
		parseCtx, cancel := context.WithTimeout(ctx, 600*time.Second)
		findings, err := llmService.ParseBatch(parseCtx, job.URL, rawHTML, "")
		cancel()

		if err != nil {
			log.Printf("  Error parsing with LLM: %v", err)
			continue
		}

		if len(findings) == 0 {
			log.Printf("  No findings extracted, skipping")
			continue
		}

		log.Printf("  ✓ Extracted %d findings from URL", len(findings))

		// Add all findings to batch
		for i, finding := range findings {
			log.Printf("    Finding %d: [%s] %q by %q | contacts=%d price=%s threat=%s",
				i+1, finding.ItemType, finding.Title, finding.Vendor, 
				len(finding.Contacts), finding.Price, finding.ThreatLevel)
			batch = append(batch, *finding)
		}

		// Mark as processed
		_, err = queueClient.AddToSet(queue.SetLLMProcessed, job.URL)
		if err != nil {
			log.Printf("  Error marking as processed: %v", err)
		}

		// Flush batch if it reaches the batch size
		if len(batch) >= batchSize {
			log.Printf("Batch size reached (%d), flushing", len(batch))
			flushBatch()
		}
	}
}
