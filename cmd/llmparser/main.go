package main

import (
	"context"
	"errors"
	"log"
	"os/signal"
	"syscall"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/filter"
	"github.com/kyree/darkweb-intel-pipeline/internal/llmparser"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
	"github.com/kyree/darkweb-intel-pipeline/internal/seeder"
)

func main() {
	log.Println("=== LLM Parser Worker ===")

	// Environment variables
	redisURL := config.GetEnv("REDIS_URL", "redis://localhost:6379")
	ollamaURL := config.GetEnv("OLLAMA_URL", "http://localhost:11434")
	model := config.GetEnv("OLLAMA_MODEL", "llama3.2:3b")
	clickhouseDSN, err := config.GetRequiredEnv("CLICKHOUSE_DSN")
	if err != nil {
		log.Fatal(err)
	}
	tableName := config.GetEnv("CLICKHOUSE_LLM_TABLE", "llm_extracted")
	rawTableName := config.GetEnv("CLICKHOUSE_RAW_TABLE", "raw")
	screenshotTableName := config.GetEnv("CLICKHOUSE_SCREENSHOT_TABLE", "screenshots")

	// Connect to Redis
	queueClient, err := queue.NewClientWithRetry(redisURL, 10, 2*time.Second)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()

	// Create LLM service with Ollama
	llmService := llmparser.NewOllamaService(ollamaURL, model)
	log.Printf("Using Ollama at %s with model: %s", ollamaURL, model)

	// Check Ollama health with retries
	log.Println("Checking Ollama connectivity...")
	maxHealthRetries := 5
	healthCheckDelay := 5 * time.Second
	var healthCheckErr error

	for i := 0; i < maxHealthRetries; i++ {
		healthCtx, healthCancel := context.WithTimeout(context.Background(), 10*time.Second)
		healthCheckErr = llmService.CheckHealth(healthCtx)
		healthCancel()

		if healthCheckErr == nil {
			log.Printf("✓ Ollama is accessible and healthy")
			break
		}

		if i < maxHealthRetries-1 {
			log.Printf("⚠ Ollama health check failed (attempt %d/%d): %v", i+1, maxHealthRetries, healthCheckErr)
			log.Printf("  Retrying in %v... (Ollama at %s - check it is running and reachable)", healthCheckDelay, ollamaURL)
			time.Sleep(healthCheckDelay)
		} else {
			log.Fatalf("❌ Ollama is not accessible after %d attempts: %v\nPlease ensure:\n  1. Ollama is running (ollama serve)\n  2. OLLAMA_URL is set correctly (currently: %s)\n  3. The host and port are reachable from this container", maxHealthRetries, healthCheckErr, ollamaURL)
		}
	}

	// Connect to ClickHouse
	store, err := llmparser.NewStore(clickhouseDSN)
	if err != nil {
		log.Fatalf("Failed to connect to ClickHouse: %v", err)
	}
	defer store.Close()

	// Ensure table exists
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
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

	// Fetch seeder keywords from Redis for LLM analysis
	seederKeywords, err := queueClient.GetRedisClient().SMembers(ctx, seeder.RedisKeyKeywords).Result()
	if err != nil {
		log.Printf("Warning: Failed to fetch seeder keywords: %v (continuing without keywords)", err)
		seederKeywords = []string{}
	} else {
		log.Printf("Loaded %d seeder keywords for LLM context", len(seederKeywords))
	}

	// Initialize filter service
	cfg := config.Load()
	redisAdapter := filter.NewRedisAdapter(queueClient.GetRedisClient())
	fileLoader := filter.NewOSFileLoader()

	// Load critical keywords from file
	criticalKeywords, err := config.LoadKeywordsFromFile(cfg.Filter.CriticalKeywordsFile)
	if err != nil {
		log.Fatalf("Failed to load critical keywords from %s: %v", cfg.Filter.CriticalKeywordsFile, err)
	}
	log.Printf("Loaded %d critical keywords from %s", len(criticalKeywords), cfg.Filter.CriticalKeywordsFile)

	filterService, err := filter.NewFilterService(redisAdapter, filter.Config{
		HazmatFilePath:     cfg.Filter.HazmatFilePath,
		DynamicKeywordsKey: cfg.Filter.DynamicKeywordsKey,
		CriticalKeywords:   criticalKeywords,
		SimhashTTL:         cfg.Filter.SimhashTTL,
	}, fileLoader)
	if err != nil {
		log.Fatalf("Failed to initialize filter service: %v", err)
	}
	log.Println("✓ Filter service initialized successfully")

	// Display filter stats
	stats := filterService.Stats()
	log.Printf("  Filter stats: %+v", stats)

	log.Println("Worker ready. Waiting for URLs to process...")

	processedCount := 0
	batchSize := config.GetEnvInt("LLMPARSER_BATCH_SIZE", 10)
	batchTimeout := config.GetEnvDuration("LLMPARSER_BATCH_TIMEOUT", 30*time.Second)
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
		// Check and move items ready for retry back to priority queue
		movedCount, err := queueClient.PopRetryReadyToPriorityQueue(queue.RetryRawToLLM, queue.QueueRawToLLM)
		if err != nil {
			log.Printf("Error checking retry queue: %v", err)
		}
		if movedCount > 0 {
			log.Printf("Moved %d items from retry queue to priority queue", movedCount)
		}

		// Check if batch timeout exceeded
		if len(batch) > 0 && time.Since(lastBatchTime) > batchTimeout {
			log.Printf("Batch timeout reached, flushing %d items", len(batch))
			flushBatch()
		}

		// Pop URL from LLM priority queue (highest score first)
		var job struct {
			URL string `json:"url"`
		}

		found, originalScore, err := queueClient.PopHighestPriorityJSON(queue.QueueRawToLLM, 2*time.Second, &job)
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

		// Check if already processed
		alreadyProcessed, err := queueClient.IsInSet(queue.SetLLMProcessed, job.URL)
		if err != nil {
			log.Printf("  Error checking processed set: %v", err)
			continue
		}
		if alreadyProcessed {
			continue
		}

		// Fast pre-filter: drop URLs that contain hazmat terms before any DB fetch.
		urlFilterResult := filterService.EvaluateURL(job.URL)
		if !urlFilterResult.ShouldProcess {
			log.Printf("  Dropping URL by hazmat pre-check: %s (%s)", job.URL, urlFilterResult.DropReason)
			queueClient.AddToSet(queue.SetLLMProcessed, job.URL)
			queueClient.ClearRetryAttempts(queue.RetryRawToLLM, job.URL)
			continue
		}

		// Fetch markdown (or HTML fallback) from ClickHouse
		content, err := rawStore.GetByURL(ctx, rawTableName, job.URL)
		if err != nil {
			log.Printf("  Error fetching from DB: %v", err)
			// Push to retry queue instead of discarding
			_, retryErr := queueClient.PushForRetry(
				queue.RetryRawToLLM,
				job,
				job.URL, // Use URL as key for tracking attempts
				err.Error(),
			)
			if retryErr != nil {
				log.Printf("  Error scheduling retry: %v", retryErr)
			}
			continue
		}

		if content == "" {
			// Check whether this URL was actively deleted by cleanup (set:filtered_out)
			// vs simply not yet crawled. Deleted URLs should be dropped immediately.
			filtered, _ := queueClient.IsInSet(queue.SetFilteredOut, job.URL)
			if filtered {
				log.Printf("  Dropping %s: deleted by cleanup (%s)", job.URL, queue.SetFilteredOut)
				queueClient.ClearRetryAttempts(queue.RetryRawToLLM, job.URL)
				continue
			}
			log.Printf("  No content found in DB for %s (not yet crawled, scheduling retry)", job.URL)
			// Push to retry queue - data might be available later
			_, retryErr := queueClient.PushForRetry(
				queue.RetryRawToLLM,
				job,
				job.URL, // Use URL as key for tracking attempts
				"no content found in database",
			)
			if retryErr != nil {
				log.Printf("  Error scheduling retry: %v", retryErr)
			}
			continue
		}

		// Apply filtering pipeline before expensive LLM processing
		filterResult := filterService.Evaluate(ctx, content)
		if !filterResult.ShouldProcess {
			// Mark as processed to avoid reprocessing
			queueClient.AddToSet(queue.SetLLMProcessed, job.URL)
			queueClient.ClearRetryAttempts(queue.RetryRawToLLM, job.URL)
			continue
		}

		// Parse with LLM (no timeout here - individual chunks have their own timeouts)
		allKeywords := append(criticalKeywords, seederKeywords...)
		results, err := llmService.Analyze(ctx, job.URL, content, allKeywords)

		if err != nil {
			log.Printf("  Error parsing with LLM: %v", err)

			// Check if this is a permanent error (irrelevant content)
			if errors.Is(err, llmparser.ErrIrrelevantContent) {
				// This is a permanent decision, mark as processed and don't retry
				log.Printf("  → Marking as processed (permanent: irrelevant content)")
				queueClient.AddToSet(queue.SetLLMProcessed, job.URL)
				queueClient.ClearRetryAttempts(queue.RetryRawToLLM, job.URL)
			} else {
				// Transient error (network, timeout, etc.), push to retry queue preserving original score
				_, retryErr := queueClient.PushForRetryPriority(
					queue.RetryRawToLLM,
					job,
					job.URL,
					err.Error(),
					originalScore,
				)
				if retryErr != nil {
					log.Printf("  Error scheduling retry: %v", retryErr)
				}
			}
			continue
		}

		if len(results) == 0 {
			log.Printf("  No threat intelligence extracted (unexpected empty results)")
			// Mark as processed to avoid retry loop
			queueClient.AddToSet(queue.SetLLMProcessed, job.URL)
			queueClient.ClearRetryAttempts(queue.RetryRawToLLM, job.URL)
			continue
		}

		log.Printf("  ✓ Extracted %d records from document", len(results))

		// Add all results to batch (separate row for each chunk extraction)
		batch = append(batch, results...)

		// Mark as processed
		_, err = queueClient.AddToSet(queue.SetLLMProcessed, job.URL)
		if err != nil {
			log.Printf("  Error marking as processed: %v", err)
		}

		// Trigger screenshot stage for LLM-analyzed URLs.
		screenshotJob := map[string]interface{}{
			"url":                 job.URL,
			"source_extracted_at": time.Now().UTC(),
		}
		screenshotQueued, screenshotErr := queueClient.PushUnique(
			queue.QueueLLMToScreenshot,
			queue.SetScreenshotQueued,
			screenshotJob,
			job.URL,
		)
		if screenshotErr != nil {
			log.Printf("  Error queueing screenshot job: %v", screenshotErr)
		} else if screenshotQueued {
			log.Printf("  ✓ Queued for screenshot capture (table: %s)", screenshotTableName)
		}

		// Clear retry attempts on success
		queueClient.ClearRetryAttempts(queue.RetryRawToLLM, job.URL)

		// Flush batch if it reaches the batch size
		if len(batch) >= batchSize {
			log.Printf("Batch size reached (%d), flushing", len(batch))
			flushBatch()
		}
	}
}
