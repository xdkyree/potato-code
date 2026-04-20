package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/contenthash"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
)

type Stats struct {
	TotalProcessed atomic.Int64
	Updated        atomic.Int64
	Skipped        atomic.Int64
	Errors         atomic.Int64
}

func main() {
	log.Println("=== Content Hash Population Tool ===")

	// Command-line flags
	dryRun := flag.Bool("dry-run", false, "Dry run mode - don't update database")
	table := flag.String("table", "raw", "ClickHouse table to process")
	workers := flag.Int("workers", 10, "Number of parallel workers")
	batchSize := flag.Int("batch-size", 1000, "Batch size for updates")
	forceUpdate := flag.Bool("force", false, "Force update even if content_hash is already set")
	flag.Parse()

	// Environment variables
	clickhouseDSN, err := config.GetRequiredEnv("CLICKHOUSE_DSN")
	if err != nil {
		log.Fatal(err)
	}

	// Connect to ClickHouse
	log.Println("Connecting to ClickHouse...")
	rawStore, err := rawstore.NewClickHouseStore(clickhouseDSN)
	if err != nil {
		log.Fatalf("Failed to connect to ClickHouse: %v", err)
	}
	defer rawStore.Close()
	log.Println("✓ Connected to ClickHouse")

	ctx := context.Background()

	// Get all URLs
	log.Printf("Fetching URLs from table '%s'...", *table)

	var query string
	if *forceUpdate {
		// Get all URLs regardless of content_hash
		query = fmt.Sprintf("SELECT DISTINCT url FROM %s ORDER BY url", *table)
	} else {
		// Only get URLs where content_hash is empty
		query = fmt.Sprintf("SELECT DISTINCT url FROM %s WHERE content_hash = '' ORDER BY url", *table)
	}

	rows, err := rawStore.GetConn().Query(ctx, query)
	if err != nil {
		log.Fatalf("Failed to query URLs: %v", err)
	}
	defer rows.Close()

	var urls []string
	for rows.Next() {
		var url string
		if err := rows.Scan(&url); err != nil {
			log.Fatalf("Failed to scan URL: %v", err)
		}
		urls = append(urls, url)
	}

	if err := rows.Err(); err != nil {
		log.Fatalf("Error iterating URLs: %v", err)
	}
	log.Printf("✓ Found %d URLs to process", len(urls))

	if len(urls) == 0 {
		log.Println("No URLs to process. Exiting.")
		return
	}

	if *dryRun {
		log.Println("\n🔍 DRY RUN MODE - No changes will be made")
	}

	// Statistics
	stats := &Stats{}
	startTime := time.Now()

	// Create worker pool
	urlChan := make(chan string, *workers*2)
	updateChan := make(chan struct {
		url  string
		hash string
	}, *batchSize)

	var wg sync.WaitGroup

	// Progress updater
	stopProgress := make(chan bool)
	go func() {
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				processed := int(stats.TotalProcessed.Load())
				updated := int(stats.Updated.Load())
				skipped := int(stats.Skipped.Load())
				errors := int(stats.Errors.Load())

				elapsed := time.Since(startTime)
				rate := float64(processed) / elapsed.Seconds()
				eta := time.Duration(float64(len(urls)-processed)/rate) * time.Second

				fmt.Printf("\r[Processing] %.1f%% | %d/%d | Rate: %.1f/s | Updated: %d | Skipped: %d | Errors: %d | ETA: %v",
					float64(processed)/float64(len(urls))*100,
					processed, len(urls), rate, updated, skipped, errors, eta.Round(time.Second))
			case <-stopProgress:
				return
			}
		}
	}()

	// Batch updater goroutine
	var updateWg sync.WaitGroup
	updateWg.Add(1)

	updateBatch := make([]struct {
		url  string
		hash string
	}, 0, *batchSize)

	go func() {
		defer updateWg.Done()

		flushBatch := func() {
			if len(updateBatch) == 0 || *dryRun {
				updateBatch = updateBatch[:0]
				return
			}

			// Build batch ALTER TABLE query
			// Note: ClickHouse doesn't have traditional UPDATE, we use ALTER TABLE
			for _, item := range updateBatch {
				ctx2 := clickhouse.Context(ctx, clickhouse.WithParameters(clickhouse.Parameters{
					"hash": item.hash,
					"url":  item.url,
				}))
				if err := rawStore.Exec(ctx2, fmt.Sprintf("ALTER TABLE %s UPDATE content_hash = {hash:String} WHERE url = {url:String}", *table)); err != nil {
					log.Printf("\n⚠ Failed to update hash for %s: %v", item.url, err)
				}
			}

			updateBatch = updateBatch[:0]
		}

		for update := range updateChan {
			updateBatch = append(updateBatch, update)

			if len(updateBatch) >= *batchSize {
				flushBatch()
			}
		}

		// Flush remaining
		flushBatch()
	}()

	// Start workers
	for i := 0; i < *workers; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for url := range urlChan {
				stats.TotalProcessed.Add(1)

				// Fetch content
				content, err := rawStore.GetByURL(ctx, *table, url)
				if err != nil {
					if stats.Errors.Load() < 10 { // Log first 10 errors only
						log.Printf("\n⚠ Worker %d: Failed to fetch %s: %v", workerID, url, err)
					}
					stats.Errors.Add(1)
					stats.Skipped.Add(1)
					continue
				}

				if content == "" {
					if stats.Skipped.Load() < 10 { // Log first 10 empty content cases
						log.Printf("\n⚠ Worker %d: Empty content for %s", workerID, url)
					}
					stats.Skipped.Add(1)
					continue
				}

				// Generate simhash
				hash := contenthash.GenerateSimHash(content)
				hashStr := fmt.Sprintf("%d", hash)

				// Send for batch update
				stats.Updated.Add(1)
				updateChan <- struct {
					url  string
					hash string
				}{url, hashStr}
			}
		}(i)
	}

	// Feed URLs to workers
	for _, url := range urls {
		urlChan <- url
	}
	close(urlChan)

	// Wait for all workers
	wg.Wait()
	close(updateChan)

	// Wait for update goroutine
	updateWg.Wait()

	stopProgress <- true
	time.Sleep(100 * time.Millisecond)

	fmt.Println() // New line after progress

	// Final statistics
	elapsed := time.Since(startTime)
	log.Printf("\n✓ Processing complete in %v", elapsed.Round(time.Second))
	log.Printf("  Total processed: %d", stats.TotalProcessed.Load())
	log.Printf("  Updated: %d", stats.Updated.Load())
	log.Printf("  Skipped: %d", stats.Skipped.Load())
	log.Printf("  Errors: %d", stats.Errors.Load())

	if !*dryRun {
		log.Println("\n⚠ Note: ClickHouse mutations are asynchronous.")
		log.Printf("  Run 'OPTIMIZE TABLE %s FINAL' to finalize updates immediately.", *table)
	}
}
