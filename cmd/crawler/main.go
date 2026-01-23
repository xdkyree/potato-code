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

	// 1. Connect to Redis queue
	queueClient, err := queue.NewClient(redisURL)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()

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

	log.Printf("Worker ready. Waiting for URLs to crawl...")
	log.Printf("Config: max_depth=%d, max_pages=%d, table=%s\n", cfg.MaxDepth, cfg.MaxPages, tableName)

	processedCount := 0

	// Main worker loop
	for {
		// Pop URL from crawl queue
		var urlData crawler.CrawlJob

		found, err := queueClient.PopJSON(queue.QueueURLsToCrawl, 5*time.Second, &urlData)
		if err != nil {
			log.Printf("Error popping from queue: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}

		if !found {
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
		rows := []rawstore.RawWebPage{
			{
				URL:        urlData.URL,
				Body:       string(result.HTMLContent), // Convert []byte to string for ClickHouse String column
				StatusCode: uint16(result.StatusCode),
				ScrapedAt:  time.Now(),
			},
		}

		// 6. Insert into ClickHouse (increased timeout for remote DB)
		insertCtx, insertCancel := context.WithTimeout(ctx, 30*time.Second)
		err = store.InsertBatch(insertCtx, tableName, rows)
		insertCancel()

		if err != nil {
			log.Printf("  Error: Failed to insert into ClickHouse: %v", err)
		} else {
			log.Printf("  ✓ Saved to DB table '%s' (%d bytes)", tableName, len(result.HTMLContent))

			// 7. Push to Parse Queue only if body is non-empty
			if strings.TrimSpace(string(result.HTMLContent)) != "" {
				// 7a. Push to traditional parse queue
				boolean, err := queueClient.PushUnique(
					queue.QueueFilesToParse,
					queue.SetProcessedFiles,
					map[string]string{
						"url": urlData.URL,
					},
					urlData.URL,
				)
				if err != nil {
					log.Printf("  Error: Failed to push to parse queue: %v", err)
				} else if boolean {
					log.Printf("  ✓ Queued for parsing")
				} else {
					log.Printf("  ✓ Already queued for parsing before")
				}

				// 7b. Push to LLM queue (parallel pipeline)
				booleanLLM, err := queueClient.PushUnique(
					queue.QueueRawToLLM,
					queue.SetLLMQueued,
					map[string]string{
						"url": urlData.URL,
					},
					urlData.URL,
				)
				if err != nil {
					log.Printf("  Error: Failed to push to LLM queue: %v", err)
				} else if booleanLLM {
					log.Printf("  ✓ Queued for LLM parsing")
				}
			} else {
				log.Printf("  - Empty body; stored in DB but not queued for parsing: %s", urlData.URL)
			}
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
	}
}
