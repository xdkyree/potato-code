package main

import (
	"context"
	"fmt"
	"log"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/contenthash"
	"github.com/kyree/darkweb-intel-pipeline/internal/crawler"
	"github.com/kyree/darkweb-intel-pipeline/internal/extractor"
	"github.com/kyree/darkweb-intel-pipeline/internal/filter"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
	"github.com/kyree/darkweb-intel-pipeline/internal/seeder"
	"github.com/kyree/darkweb-intel-pipeline/internal/torhttp"
)

func main() {
	log.Println("=== Crawler Worker ===")

	// Create context with cancellation for graceful shutdown
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()

	redisURL := config.GetEnv("REDIS_URL", "redis://localhost:6379")
	torHost := config.GetEnv("TOR_SOCKS_HOST", "tor")
	torPortStr := config.GetEnv("TOR_SOCKS_PORT", "9050")
	torPort, err := strconv.Atoi(torPortStr)
	if err != nil {
		log.Fatalf("invalid TOR_SOCKS_PORT %q: %v", torPortStr, err)
	}
	clickhouseDSN, err := config.GetRequiredEnv("CLICKHOUSE_DSN")
	if err != nil {
		log.Fatal(err)
	}

	tableName := config.GetEnv("CLICKHOUSE_RAW_TABLE", "raw")

	// 1. Connect to Redis queue with retry logic
	queueClient, err := queue.NewClientWithRetry(redisURL, 10, 2*time.Second)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()

	// 1.5. Wait for seeder to be ready (optional: can be disabled with env var)
	waitForSeeder := config.GetEnv("WAIT_FOR_SEEDER", "true")
	if waitForSeeder == "true" {
		log.Println("Waiting for seeder to complete first cycle...")
		// Get direct Redis client from queue client to check key
		redisClient := queueClient.GetRedisClient()
		for {
			val, err := redisClient.Get(ctx, seeder.RedisKeyReady).Result()
			if err == nil && val == "1" {
				log.Println("✓ Seeder is ready, starting crawler...")
				break
			}
			log.Println("  Seeder not ready yet, waiting 5 seconds...")
			select {
			case <-ctx.Done():
				log.Fatalf("shutdown before seeder ready: %v", ctx.Err())
			case <-time.After(5 * time.Second):
			}
		}
	}

	// 2. Create Tor HTTP client
	torClient, err := torhttp.NewTorHTTPClient(torhttp.ClientConfig{
		SocksHost: torHost,
		SocksPort: torPort,
		UserAgent: config.DefaultUserAgent,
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
		TorProxyAddr:   fmt.Sprintf("socks5://%s:%d", torHost, torPort),
	}

	service := crawler.NewService(torClient, cfg)

	// 4. Initialize ClickHouse Store
	store, err := rawstore.NewClickHouseStore(clickhouseDSN)
	if err != nil {
		log.Fatalf("Failed to create ClickHouse store: %v", err)
	}
	// Ensure we close the connection when the worker stops
	defer store.Close()

	// 4.5. Ensure required tables exist
	log.Printf("Ensuring ClickHouse table '%s' exists...", tableName)
	tableCtx, tableCancel := context.WithTimeout(ctx, 30*time.Second)
	if err := store.EnsureTable(tableCtx, tableName); err != nil {
		tableCancel()
		log.Fatalf("Failed to ensure table '%s' exists: %v", tableName, err)
	}
	tableCancel()
	log.Printf("✓ Table '%s' ready", tableName)

	// 5. Initialize hazmat filter
	cfgData := config.Load()
	hazmatFilter := filter.NewHazmatFilter()
	fileLoader := filter.NewOSFileLoader()
	if err := hazmatFilter.LoadTermsFromFile(cfgData.Filter.HazmatFilePath, fileLoader); err != nil {
		log.Fatalf("Failed to load hazmat terms from %s: %v", cfgData.Filter.HazmatFilePath, err)
	}
	log.Printf("✓ Loaded %d hazmat terms from %s", hazmatFilter.TermCount(), cfgData.Filter.HazmatFilePath)

	// Initialize semantic deduplication for crawler with a dedicated key so
	// crawler-stage dedup does not interfere with llmparser-stage dedup memory.
	crawlerSimhashSetKey := config.GetEnv("CRAWLER_SIMHASH_SET_KEY", "crawler:simhash")
	crawlerDedupAdapter := filter.NewRedisAdapterWithSimhashKey(queueClient.GetRedisClient(), crawlerSimhashSetKey)
	crawlerDedupFilter := filter.NewDedupFilter(crawlerDedupAdapter, cfgData.Filter.SimhashTTL)
	log.Printf("✓ Crawler semantic dedup enabled (key: %s, threshold: <=%d, ttl: %v)",
		crawlerSimhashSetKey, filter.HammingDistanceThreshold, cfgData.Filter.SimhashTTL)

	log.Printf("Worker ready. Waiting for URLs to crawl...")
	log.Printf("Config: max_depth=%d, max_pages=%d, table=%s\n", cfg.MaxDepth, cfg.MaxPages, tableName)

	processedCount := 0
	droppedHazmatCount := 0
	batchSize := config.GetEnvInt("CRAWLER_BATCH_SIZE", 10)
	batchTimeout := config.GetEnvDuration("CRAWLER_BATCH_TIMEOUT", 30*time.Second)
	var batchRows []rawstore.RawWebPage
	var batchURLsToQueue []string // Track URLs to queue after successful batch insert
	lastBatchTime := time.Now()

	// Flush batch helper
	flushBatch := func() {
		if len(batchRows) == 0 {
			return
		}

		// Calculate total size of batch for debugging (Markdown only now)
		totalBytes := 0
		for _, row := range batchRows {
			totalBytes += len(row.Markdown)
		}
		log.Printf("Flushing batch: %d rows, ~%d KB total Markdown", len(batchRows), totalBytes/1024)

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

			// Now that data is in DB, queue URLs for extraction (HardIOC extraction + conditional LLM)
			for _, url := range batchURLsToQueue {
				success, err := queueClient.PushUnique(
					queue.QueueFilesToExtract,
					queue.SetExtractQueued,
					map[string]string{"url": url},
					url,
				)
				if err != nil {
					log.Printf("  Error: Failed to queue %s for extraction: %v", url, err)
				} else if success {
					log.Printf("  ✓ Queued %s for extraction", url)
				}
			}
		}

		batchRows = nil
		batchURLsToQueue = nil
		lastBatchTime = time.Now()
	}

	// Main worker loop
	for {
		// Check and move items ready for retry back to main queue
		movedCount, err := queueClient.PopRetryReady(queue.RetryURLsToCrawl, queue.QueueURLsToCrawl)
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
				log.Printf("Idle. Processed: %d (dropped hazmat: %d) | Queue stats: %v", processedCount, droppedHazmatCount, stats)
			}
			continue
		}

		// Fast pre-filter: drop URLs with hazmat terms before crawl/fetch work.
		if containsHazmatURL, matchedTerm := hazmatFilter.ContainsHazmatTermInURL(urlData.URL); containsHazmatURL {
			log.Printf("  ⚠ HAZMAT-URL: Dropping queued URL (matched term: %s): %s", matchedTerm, urlData.URL)
			droppedHazmatCount++
			if droppedHazmatCount%10 == 0 {
				log.Printf("  [Stats] Dropped %d hazmat URLs so far", droppedHazmatCount)
			}
			_, _ = queueClient.AddToSet(queue.SetFilteredOut, urlData.URL)
			queueClient.ClearRetryAttempts(queue.RetryURLsToCrawl, urlData.URL)
			continue
		}

		// Crawl the URL
		result, err := service.CrawlSingleURL(urlData.URL, urlData.Depth)
		if err != nil {
			log.Printf("  Warning: Crawl failed: %v", err)
			if isNonRetriableCrawlError(err) {
				log.Printf("  - Non-retriable network error, dropping URL without retry: %s", urlData.URL)
				continue
			}
			// Push to retry queue instead of discarding
			_, retryErr := queueClient.PushForRetry(
				queue.RetryURLsToCrawl,
				urlData,
				urlData.URL, // Use URL as key for tracking attempts
				err.Error(),
			)
			if retryErr != nil {
				log.Printf("  Error scheduling retry: %v", retryErr)
			}
			continue
		}

		// Fast post-fetch filter: reject obvious hazmat pages before Markdown conversion.
		if result.HTMLContent != "" {
			containsHazmatHTML, matchedTerm := hazmatFilter.ContainsHazmatTerm(result.HTMLContent)
			if containsHazmatHTML {
				log.Printf("  ⚠ HAZMAT-CONTENT: Dropping fetched URL from raw HTML (matched term: %s): %s", matchedTerm, urlData.URL)
				droppedHazmatCount++
				if droppedHazmatCount%10 == 0 {
					log.Printf("  [Stats] Dropped %d hazmat URLs so far", droppedHazmatCount)
				}
				continue
			}
		}

		// Convert HTML to Markdown for downstream processing
		markdown := ""
		if len(result.HTMLContent) > 0 {
			md, err := extractor.HTMLToMarkdown(string(result.HTMLContent))
			if err != nil {
				log.Printf("  Warning: Markdown conversion failed: %v", err)
				markdown = extractor.ExtractTextFromHTML(string(result.HTMLContent))
			} else {
				markdown = md
			}
		}

		// Check for hazmat content BEFORE storing
		if markdown != "" {
			containsHazmat, matchedTerm := hazmatFilter.ContainsHazmatTerm(markdown)
			if containsHazmat {
				log.Printf("  ⚠ HAZMAT-CONTENT: Dropping fetched URL (matched term: %s): %s", matchedTerm, urlData.URL)
				droppedHazmatCount++
				if droppedHazmatCount%10 == 0 {
					log.Printf("  [Stats] Dropped %d hazmat URLs so far", droppedHazmatCount)
				}
				continue
			}
		}

		// Semantic SimHash dedupe before DB buffering (markdown preferred).
		dedupText := strings.TrimSpace(markdown)
		if dedupText == "" {
			dedupText = strings.TrimSpace(string(result.HTMLContent))
		}
		if dedupText != "" {
			isDuplicate, reason := crawlerDedupFilter.CheckDuplicate(ctx, dedupText)
			if isDuplicate {
				log.Printf("  ⚠ SEMANTIC-DUP: Dropping near-duplicate before DB save (%s): %s", reason, urlData.URL)
				processedCount++
				continue
			}
			if reason != "" {
				log.Printf("  Warning: Semantic dedup check degraded for %s: %s", urlData.URL, reason)
			}
		}

		// Compute content hash for deduplication (markdown preferred, fallback to raw HTML)
		contentHash := contenthash.GenerateContentHash(markdown)
		if markdown == "" {
			contentHash = contenthash.GenerateContentHash(string(result.HTMLContent))
		}

		// Check if content hash already exists (detect mirrors/duplicates)
		alreadyProcessedContent, err := queueClient.IsInSet(queue.SetCrawledContentHash, contentHash)
		if err != nil {
			log.Printf("  Warning: Failed to check content hash: %v", err)
		}

		if alreadyProcessedContent {
			log.Printf("  ⚠ Duplicate content detected (hash: %s), skipping storage and processing", contentHash[:16])
			// Still count as processed but don't store or queue
			processedCount++
			continue
		}

		// Mark content hash as seen
		_, err = queueClient.AddToSet(queue.SetCrawledContentHash, contentHash)
		if err != nil {
			log.Printf("  Warning: Failed to mark content hash as seen: %v", err)
		}

		// Prepare row for ClickHouse (Markdown only, no HTML storage)
		row := rawstore.RawWebPage{
			URL:         urlData.URL,
			Body:        "",       // No longer storing HTML
			Markdown:    markdown, // Store converted Markdown only
			StatusCode:  uint16(result.StatusCode),
			ScrapedAt:   time.Now(),
			ContentHash: contentHash, // Store content hash for deduplication
		}

		// Add to batch
		batchRows = append(batchRows, row)
		log.Printf("  ✓ Crawled (%d chars Markdown), added to batch (%d/%d)",
			len(markdown), len(batchRows), batchSize)

		// Clear retry attempts on success
		queueClient.ClearRetryAttempts(queue.RetryURLsToCrawl, urlData.URL)

		// Track URL for queuing after batch is flushed (only if markdown is non-empty)
		if strings.TrimSpace(markdown) != "" {
			batchURLsToQueue = append(batchURLsToQueue, urlData.URL)
		} else {
			log.Printf("  - Empty body; will be stored in DB but not queued for extraction: %s", urlData.URL)
		}

		log.Printf("  ✓ Discovered %d links", len(result.DiscoveredTargets))

		// Queue discovered URLs
		newCrawlURLs := 0
		skippedDepth := 0
		skippedSeen := 0
		skippedHazmatURL := 0

		for _, target := range result.DiscoveredTargets {
			// Check depth limit first (fail fast)
			if target.Depth > cfg.MaxDepth {
				skippedDepth++
				continue
			}

			// Skip discovered URLs that already match hazmat terms.
			if containsHazmatURL, _ := hazmatFilter.ContainsHazmatTermInURL(target.URL); containsHazmatURL {
				droppedHazmatCount++
				skippedHazmatURL++
				continue
			}

			// Atomically check-and-enqueue to eliminate the TOCTOU race where two
			// crawler replicas both see IsInSet→false for the same URL and queue it twice.
			added, err := queueClient.PushUnique(
				queue.QueueURLsToCrawl,
				queue.SetCrawledURLs,
				crawler.CrawlJob{URL: target.URL, Depth: target.Depth},
				target.URL,
			)
			if err != nil {
				log.Printf("  Error queuing %s: %v", target.URL, err)
				continue
			}
			if !added {
				skippedSeen++
				continue
			}
			newCrawlURLs++
		}

		log.Printf("  ✓ Queued %d new URLs (skipped: %d too deep, %d already seen, %d hazmat-url)",
			newCrawlURLs, skippedDepth, skippedSeen, skippedHazmatURL)

		processedCount++

		// Flush batch if it reaches the batch size
		if len(batchRows) >= batchSize {
			log.Printf("Batch size reached (%d), flushing", len(batchRows))
			flushBatch()
		}
	}
}

func isNonRetriableCrawlError(err error) bool {
	if err == nil {
		return false
	}

	msg := strings.ToLower(err.Error())
	nonRetriableMarkers := []string{
		"host unreachable",
		"no more hsdir available to query",
		"resolve failed",
		"lookup .onion: no such host",
	}

	for _, marker := range nonRetriableMarkers {
		if strings.Contains(msg, marker) {
			return true
		}
	}

	return false
}
