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
	model := config.GetEnv("OLLAMA_MODEL", "qwen2.5:0.5b")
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

	// Main worker loop
	for {
		// Pop URL from LLM queue
		var job struct {
			URL string `json:"url"`
		}

		found, err := queueClient.PopJSON(queue.QueueRawToLLM, 5*time.Second, &job)
		if err != nil {
			log.Printf("Error popping from queue: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}

		if !found {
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

		// Parse with LLM
		parseCtx, cancel := context.WithTimeout(ctx, 600*time.Second)
		extracted, err := llmService.Parse(parseCtx, job.URL, rawHTML)
		cancel()

		if err != nil {
			log.Printf("  Error parsing with LLM: %v", err)
			continue
		}

		log.Printf("  ✓ Extracted: title=%q author=%q contacts=%d threat=%s",
			extracted.ThreadTitle, extracted.Author, len(extracted.Contacts), extracted.ThreatLevel)

		// Store in ClickHouse
		insertCtx, insertCancel := context.WithTimeout(ctx, 10*time.Second)
		err = store.Insert(insertCtx, tableName, extracted)
		insertCancel()

		if err != nil {
			log.Printf("  Error storing in DB: %v", err)
			continue
		}

		// Mark as processed
		_, err = queueClient.AddToSet(queue.SetLLMProcessed, job.URL)
		if err != nil {
			log.Printf("  Error marking as processed: %v", err)
		}

		log.Printf("  ✓ Saved to %s", tableName)
		processedCount++
	}
}
