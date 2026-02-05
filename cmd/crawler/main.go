package main

import (
	"context"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/crawler"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
	"github.com/kyree/darkweb-intel-pipeline/internal/torhttp"
)

func main() {
	log.Println("=== Crawler Worker ===")

	// Create context with cancellation for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	redisURL := config.GetEnv("REDIS_URL", "redis://localhost:6379")
	torHost := config.GetEnv("TOR_SOCKS_HOST", "tor")
	torPortStr := config.GetEnv("TOR_SOCKS_PORT", "9050")
	torPort, _ := strconv.Atoi(torPortStr)
	clickhouseDSN := os.Getenv("CLICKHOUSE_DSN")
	if clickhouseDSN == "" {
		log.Fatal("CLICKHOUSE_DSN environment variable is required")
	}

	tableName := config.GetEnv("CLICKHOUSE_RAW_TABLE", "raw")

// 1. Connect to Redis queue with retry logic
var queueClient *queue.Client
maxRetries := 10
retryDelay := 2 * time.Second

for i := 0; i < maxRetries; i++ {
var err error
queueClient, err = queue.NewClient(redisURL)
if err == nil {
break
}

if i < maxRetries-1 {
log.Printf("Failed to connect to Redis (attempt %d/%d): %v", i+1, maxRetries, err)
log.Printf("Retrying in %v...", retryDelay)
time.Sleep(retryDelay)
retryDelay *= 2 // Exponential backoff
} else {
log.Fatalf("Failed to connect to Redis after %d attempts: %v", maxRetries, err)
}
	}
	defer queueClient.Close()

// 1.5. Wait for seeder to be ready (optional: can be disabled with env var)
waitForSeeder := config.GetEnv("WAIT_FOR_SEEDER", "true")
if waitForSeeder == "true" {
log.Println("Waiting for seeder to complete first cycle...")
// Get direct Redis client from queue client to check key
redisClient := queueClient.GetRedisClient()
for {
val, err := redisClient.Get(ctx, "seeder:ready").Result()
if err == nil && val == "1" {
log.Println("✓ Seeder is ready, starting crawler...")
break
}
log.Println("  Seeder not ready yet, waiting 5 seconds...")
time.Sleep(5 * time.Second)
}
}

// 2. Create Tor HTTP client
torClient, err := torhttp.NewTorHTTPClient(torhttp.ClientConfig{
		SocksHost: torHost,
		SocksPort: torPort,
		UserAgent: "Mozilla/5.0 (Windows NT 10.0; rv:91.0) Gecko/20100101 Firefox/91.0",
		Timeout:   60 * time.Second,
	})
	if err != nil {
		log.Fatalf("Failed to create Tor client: %v", err)
	}

	// 3. Configure crawler
	cfg := crawler.CrawlConfig{
		MaxDepth:       999,   // Effectively unlimited - prevents depth overflow
		MaxPages:       1000,  // Only used by Crawl() method, not CrawlSingleURL
		SameDomainOnly: false, // Follow ALL .onion links - never-ending crawl across dark web
	}

	service := crawler.NewService("", torClient, cfg)

	// 4. Initialize ClickHouse Store
	store, err := rawstore.NewClickHouseStore(clickhouseDSN)
	if err != nil {
		log.Fatalf("Failed to create ClickHouse store: %v", err)
	}
	// Ensure we close the connection when the worker stops
	defer store.Close()

	// 4.5. Ensure database exists
	log.Printf("Ensuring ClickHouse database 'darkweb' exists...")
	dbCtx, dbCancel := context.WithTimeout(ctx, 30*time.Second)
	if err := store.EnsureDatabase(dbCtx, "darkweb"); err != nil {
		dbCancel()
		log.Fatalf("Failed to ensure database exists: %v", err)
	}
	dbCancel()
	log.Printf("✓ Database 'darkweb' ready")

	// 4.6. Ensure required tables exist
	log.Printf("Ensuring ClickHouse table '%s' exists...", tableName)
	tableCtx, tableCancel := context.WithTimeout(ctx, 30*time.Second)
	if err := store.EnsureTable(tableCtx, tableName); err != nil {
		tableCancel()
		log.Fatalf("Failed to ensure table '%s' exists: %v", tableName, err)
	}
	tableCancel()
	log.Printf("✓ Table '%s' ready", tableName)

	log.Printf("Worker ready. Waiting for URLs to crawl...")
	log.Printf("Config: max_depth=%d, max_pages=%d, table=%s\n", cfg.MaxDepth, cfg.MaxPages, tableName)

	processedCount := 0
	batchSize := 10
	batchTimeout := 30 * time.Second
	var batchRows []rawstore.RawWebPage
	var batchURLsToQueue []string // Track URLs to queue after successful batch insert
	lastBatchTime := time.Now()

	// Flush batch helper
	flushBatch := func() {
		if len(batchRows) == 0 {
			return
		}
		
		// Calculate total size of batch for debugging
		totalBytes := 0
		for _, row := range batchRows {
			totalBytes += len(row.Body)
		}
		log.Printf("Flushing batch: %d rows, ~%d KB total HTML", len(batchRows), totalBytes/1024)
		
		insertCtx, insertCancel := context.WithTimeout(ctx, 180*time.Second)
		startTime := time.Now()
		err := store.InsertBatch(insertCtx, tableName, batchRows)
		duration := time.Since(startTime)
		insertCancel()

		if err != nil {
			log.Printf("  Error: Failed to insert batch into ClickHouse after %v: %v", duration, err)
			// Don't queue URLs if batch insert failed
		} else {
			log.Printf("  ✓ Saved batch of %d pages to DB table '%s' in %v (%.2f KB/s)", 
				len(batchRows), tableName, duration, float64(totalBytes)/1024/duration.Seconds())
			
			// Now that data is in DB, queue URLs for processing
			for _, url := range batchURLsToQueue {
				// Queue for traditional parsing
				boolean, err := queueClient.PushUnique(
					queue.QueueFilesToParse,
					queue.SetProcessedFiles,
					map[string]string{"url": url},
					url,
				)
				if err != nil {
					log.Printf("  Error: Failed to push %s to parse queue: %v", url, err)
				} else if boolean {
					log.Printf("  ✓ Queued %s for parsing", url)
				}

				// Queue for LLM parsing
				booleanLLM, err := queueClient.PushUnique(
					queue.QueueRawToLLM,
					queue.SetLLMQueued,
					map[string]string{"url": url},
					url,
				)
				if err != nil {
					log.Printf("  Error: Failed to push %s to LLM queue: %v", url, err)
				} else if booleanLLM {
					log.Printf("  ✓ Queued %s for LLM parsing", url)
				}
			}
		}
		
		batchRows = nil
		batchURLsToQueue = nil
		lastBatchTime = time.Now()
	}

	// Main worker loop
	for {
		// Check if batch timeout exceeded
		if len(batchRows) > 0 && time.Since(lastBatchTime) > batchTimeout {
			log.Printf("Batch timeout reached, flushing %d items", len(batchRows))
			flushBatch()
		}

		// Pop URL from crawl queue with shorter timeout to check batch more frequently
		var urlData crawler.CrawlJob

		found, err := queueClient.PopJSON(queue.QueueURLsToCrawl, 2*time.Second, &urlData)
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

		log.Printf("Crawling [depth=%d]: %s", urlData.Depth, urlData.URL)

		// Crawl the URL
		result, err := service.CrawlSingleURL(urlData.URL, urlData.Depth)
		if err != nil {
			log.Printf("  Warning: Crawl failed: %v", err)
			continue
		}

		// 5. Prepare Data for ClickHouse using shared rawstore.RawWebPage
		row := rawstore.RawWebPage{
			URL:        urlData.URL,
			Body:       string(result.HTMLContent), // Convert []byte to string for ClickHouse String column
			StatusCode: uint16(result.StatusCode),
			ScrapedAt:  time.Now(),
		}

		// Add to batch
		batchRows = append(batchRows, row)
		log.Printf("  ✓ Crawled (%d bytes), added to batch (%d/%d)", len(result.HTMLContent), len(batchRows), batchSize)

		// 7. Track URL for queuing AFTER batch is flushed (only if body is non-empty)
		if strings.TrimSpace(string(result.HTMLContent)) != "" {
			batchURLsToQueue = append(batchURLsToQueue, urlData.URL)
		} else {
			log.Printf("  - Empty body; will be stored in DB but not queued for parsing: %s", urlData.URL)
		}

		log.Printf("  ✓ Discovered %d links", len(result.DiscoveredTargets))

		// 8. Queue discovered URLs
		newCrawlURLs := 0
		skippedDepth := 0
		skippedSeen := 0
		
		for _, target := range result.DiscoveredTargets {
			// Check depth limit first (fail fast)
			if target.Depth > cfg.MaxDepth {
				skippedDepth++
				continue
			}

			// Check if already seen/queued
			alreadySeen, err := queueClient.IsInSet(queue.SetCrawledURLs, target.URL)
			if err != nil {
				log.Printf("  Error checking seen set: %v", err)
				continue
			}

			if alreadySeen {
				skippedSeen++
				continue
			}

			// Mark as seen only when actually queueing
			_, err = queueClient.AddToSet(queue.SetCrawledURLs, target.URL)
			if err != nil {
				log.Printf("  Error adding to seen set: %v", err)
				continue
			}

			// Queue for crawling
			err = queueClient.Push(
				queue.QueueURLsToCrawl,
				map[string]interface{}{
					"url":   target.URL,
					"depth": target.Depth,
				},
			)
			if err == nil {
				newCrawlURLs++
			}
		}

		log.Printf("  ✓ Queued %d new URLs (skipped: %d too deep, %d already seen)", 
			newCrawlURLs, skippedDepth, skippedSeen)
		
		processedCount++

		// Flush batch if it reaches the batch size
		if len(batchRows) >= batchSize {
			log.Printf("Batch size reached (%d), flushing", len(batchRows))
			flushBatch()
		}
	}
}
