package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/filter"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
)

type CleanupStats struct {
	TotalProcessed    atomic.Int64
	PassedFilters     atomic.Int64
	DroppedNoKeywords atomic.Int64
	DroppedHazmat     atomic.Int64
	DroppedDuplicate  atomic.Int64
	SimhashesUpdated  atomic.Int64
	DeletedFromDB     atomic.Int64
	Errors            atomic.Int64

	// Latest dropped item details (guarded by mu)
	mu                    sync.Mutex
	LatestDroppedURL      string
	LatestDroppedReason   string
	LatestDroppedKeywords []string
	LatestDroppedHazmat   string
}

func (s *CleanupStats) SetLatestDropped(url, reason string, keywords []string, hazmat string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.LatestDroppedURL = url
	s.LatestDroppedReason = reason
	s.LatestDroppedKeywords = keywords
	s.LatestDroppedHazmat = hazmat
}

func (s *CleanupStats) GetLatestDropped() (url, reason string, keywords []string, hazmat string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.LatestDroppedURL, s.LatestDroppedReason, s.LatestDroppedKeywords, s.LatestDroppedHazmat
}

func main() {
	log.Println("=== Database Cleanup & Simhash Update Tool ===")

	// Command-line flags
	dryRun := flag.Bool("dry-run", false, "Dry run mode - report what would be cleaned without making changes")
	batchSize := flag.Int("batch-size", 100, "Batch size for database deletion operations")
	clearExisting := flag.Bool("clear-existing", false, "Clear existing simhash data before rebuilding")
	table := flag.String("table", "raw", "ClickHouse table to process")
	deleteFromDB := flag.Bool("delete-from-db", false, "Delete filtered content from database (not just mark in Redis)")
	workers := flag.Int("workers", 10, "Number of parallel workers for processing")
	skipDedup := flag.Bool("skip-dedup", false, "Skip deduplication stage (useful during cleanup to avoid false positives)")
	flag.Parse()

	// Environment variables
	redisURL := config.GetEnv("REDIS_URL", "redis://localhost:6379")
	clickhouseDSN := os.Getenv("CLICKHOUSE_DSN")
	if clickhouseDSN == "" {
		log.Fatal("CLICKHOUSE_DSN environment variable is required")
	}

	// Connect to Redis
	log.Println("Connecting to Redis...")
	queueClient, err := queue.NewClient(redisURL)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()
	log.Println("✓ Connected to Redis")

	// Connect to ClickHouse
	log.Println("Connecting to ClickHouse...")
	rawStore, err := rawstore.NewClickHouseStore(clickhouseDSN)
	if err != nil {
		log.Fatalf("Failed to connect to ClickHouse: %v", err)
	}
	defer rawStore.Close()
	log.Println("✓ Connected to ClickHouse")

	// Initialize filter service
	log.Println("Initializing filter service...")
	cfg := config.Load()
	redisAdapter := filter.NewRedisAdapter(queueClient.GetRedisClient())
	fileLoader := filter.NewOSFileLoader()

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
	log.Println("✓ Filter service initialized")

	// Configure deduplication behavior
	if *skipDedup {
		filterService.SetSkipDedup(true)
		log.Println("⚠ Deduplication stage is DISABLED")
	}

	stats := filterService.Stats()
	log.Printf("  Filter stats: %+v", stats)

	// Clear existing simhash data if requested
	ctx := context.Background()
	if *clearExisting && !*dryRun {
		log.Println("Clearing existing simhash data...")
		redisClient := queueClient.GetRedisClient()
		deleted, err := redisClient.Del(ctx, filter.SimhashSetKey).Result()
		if err != nil {
			log.Printf("⚠ Warning: Failed to clear simhash set: %v", err)
		} else {
			log.Printf("✓ Cleared %d existing simhashes", deleted)
		}
	}

	// Get all URLs from the database
	log.Printf("Fetching all URLs from table '%s'...", *table)
	urls, err := rawStore.GetAllURLs(ctx, *table)
	if err != nil {
		log.Fatalf("Failed to fetch URLs: %v", err)
	}
	log.Printf("✓ Found %d URLs to process", len(urls))

	if len(urls) == 0 {
		log.Println("No URLs to process. Exiting.")
		return
	}

	if *dryRun {
		log.Println("\n🔍 DRY RUN MODE - No changes will be made")
	}

	if *deleteFromDB {
		log.Println("\n⚠️  DELETE MODE ENABLED - Filtered content will be PERMANENTLY REMOVED from database")
		log.Println("   Tables: main table (" + *table + "), hard_iocs, llm_extracted")
	}

	// Collect URLs to delete (for batch deletion)
	var urlsToDelete []string
	var urlsToDeleteMu sync.Mutex
	var deletedURLsList []string // Track all deleted URLs for final file output
	var deletedURLsMu sync.Mutex

	// Initialize stats before starting workers
	cleanupStats := &CleanupStats{}

	// Deletion channel and worker
	deletionChan := make(chan []string, 10) // Channel for deletion batches
	var deletionWg sync.WaitGroup

	if *deleteFromDB && !*dryRun {
		// Start deletion worker that processes batches immediately
		deletionWg.Add(1)
		go func() {
			defer deletionWg.Done()
			tables := []string{*table, "hard_iocs", "llm_extracted"}

			for batch := range deletionChan {
				if len(batch) == 0 {
					continue
				}

				// Delete this batch from all tables
				for _, tbl := range tables {
					query := fmt.Sprintf("ALTER TABLE %s DELETE WHERE url IN (?)", tbl)
					deleteCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
					err := rawStore.Exec(deleteCtx, query, batch)
					cancel()
					if err != nil {
						// Silently ignore errors for non-existent tables or missing URLs
						continue
					}
				}

				// Evict deleted URLs from Redis queue-tracking sets so the LLM parser
				// drops them immediately instead of cycling through retries.
				redisClient := queueClient.GetRedisClient()
				for _, u := range batch {
					// Remove from dedup sets so re-crawled content can be re-queued later
					redisClient.SRem(ctx, queue.SetLLMQueued, u)
					redisClient.SRem(ctx, queue.SetLLMProcessed, u)
					// set:filtered_out is already set per-URL by the worker above;
					// the LLM parser checks this set to distinguish "deleted" from "not yet crawled".
				}

				// Track deleted URLs
				deletedURLsMu.Lock()
				deletedURLsList = append(deletedURLsList, batch...)
				deletedURLsMu.Unlock()

				cleanupStats.DeletedFromDB.Add(int64(len(batch)))
			}
		}()
	}

	// Process URLs with parallel workers
	startTime := time.Now()

	log.Printf("\nProcessing %d URLs with %d parallel workers...\n", len(urls), *workers)
	fmt.Println() // Space for progress bar

	// Suppress filter logs during processing to keep progress bar clean
	logOutput := log.Writer()
	log.SetOutput(io.Discard)
	defer log.SetOutput(logOutput)

	// Channel for URL distribution
	urlChan := make(chan string, *workers*2)
	var wg sync.WaitGroup
	var progressMu sync.Mutex

	// Progress updater goroutine
	stopProgress := make(chan bool)
	go func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		lastUpdate := ""
		for {
			select {
			case <-ticker.C:
				progressMu.Lock()
				processed := int(cleanupStats.TotalProcessed.Load())
				if processed > 0 {
					elapsed := time.Since(startTime)
					rate := float64(processed) / elapsed.Seconds()
					eta := time.Duration(float64(len(urls)-processed)/rate) * time.Second

					// Get latest dropped item
					droppedURL, droppedReason, droppedKeywords, droppedHazmat := cleanupStats.GetLatestDropped()

					// Build progress line
					progressLine := fmt.Sprintf("\r[Processing] %.1f%% | %d/%d | Rate: %.1f/s | ETA: %v",
						float64(processed)/float64(len(urls))*100, processed, len(urls), rate, eta.Round(time.Second))

					// Build dropped item info line if we have one
					droppedLine := ""
					if droppedURL != "" {
						truncURL := droppedURL
						if len(truncURL) > 200 {
							truncURL = truncURL[:197] + "..."
						}

						// Format keywords
						keywordsStr := "none"
						if len(droppedKeywords) > 0 {
							if len(droppedKeywords) <= 2 {
								keywordsStr = strings.Join(droppedKeywords, ", ")
							} else {
								keywordsStr = fmt.Sprintf("%s, %s +%d", droppedKeywords[0], droppedKeywords[1], len(droppedKeywords)-2)
							}
							if len(keywordsStr) > 30 {
								keywordsStr = keywordsStr[:27] + "..."
							}
						}

						// Format hazmat
						hazmatStr := "none"
						if droppedHazmat != "" {
							hazmatStr = droppedHazmat
							if len(hazmatStr) > 20 {
								hazmatStr = hazmatStr[:17] + "..."
							}
						}

						// Format duplicate/simhash info
						dupStr := "no"
						if strings.HasPrefix(droppedReason, "duplicate") {
							dupStr = "YES"
							// Extract similarity if present (e.g., "duplicate (97.9% similar)")
							if strings.Contains(droppedReason, "(") {
								start := strings.Index(droppedReason, "(")
								end := strings.Index(droppedReason, ")")
								if start != -1 && end != -1 && end > start {
									dupStr = droppedReason[start+1 : end]
								}
							}
						}

						droppedLine = fmt.Sprintf("\n✗ %-180s | KW: %-25s | Hazmat: %-15s | Dup: %-15s", truncURL, keywordsStr, hazmatStr, dupStr)
					}

					update := progressLine + droppedLine
					if update != lastUpdate {
						// Clear current line and line above if there was a dropped line before
						if lastUpdate != "" && strings.Contains(lastUpdate, "\n") {
							fmt.Print("\r\033[K\033[1A\033[K")
						} else {
							fmt.Print("\r\033[K")
						}
						fmt.Print(update)
						lastUpdate = update
					}
				}
				progressMu.Unlock()
			case <-stopProgress:
				return
			}
		}
	}()

	// Start worker pool
	for i := 0; i < *workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for url := range urlChan {
				cleanupStats.TotalProcessed.Add(1)

				// Fetch content
				content, err := rawStore.GetByURL(ctx, *table, url)
				if err != nil || content == "" {
					cleanupStats.Errors.Add(1)
					continue
				}

				// Apply filter pipeline
				filterResult := filterService.Evaluate(ctx, content)

				if !filterResult.ShouldProcess {
					// Content should be filtered out
					switch {
					case filterResult.DropReason == "no critical keywords found":
						cleanupStats.DroppedNoKeywords.Add(1)
					case len(filterResult.DropReason) > 19 && filterResult.DropReason[:19] == "contains hazmat term":
						cleanupStats.DroppedHazmat.Add(1)
					case len(filterResult.DropReason) > 10 && filterResult.DropReason[:9] == "duplicate":
						cleanupStats.DroppedDuplicate.Add(1)
					}

					// Track latest dropped item for display
					cleanupStats.SetLatestDropped(url, filterResult.DropReason, filterResult.MatchedKeywords, filterResult.HazmatTerm)

					if !*dryRun {
						queueClient.AddToSet("set:filtered_out", url)
						if *deleteFromDB {
							// Collect for batch deletion
							urlsToDeleteMu.Lock()
							urlsToDelete = append(urlsToDelete, url)

							// Check if batch is full
							if len(urlsToDelete) >= *batchSize {
								// Send batch for immediate deletion
								batchCopy := make([]string, len(urlsToDelete))
								copy(batchCopy, urlsToDelete)
								deletionChan <- batchCopy
								urlsToDelete = urlsToDelete[:0] // Reset slice
							}
							urlsToDeleteMu.Unlock()
						}
					}
				} else {
					// Content passed filters
					cleanupStats.PassedFilters.Add(1)
					cleanupStats.SimhashesUpdated.Add(1)
				}
			}
		}()
	}

	// Feed URLs to workers
	for _, url := range urls {
		urlChan <- url
	}
	close(urlChan)

	// Wait for all workers to complete
	wg.Wait()
	stopProgress <- true
	time.Sleep(200 * time.Millisecond) // Give progress goroutine time to stop

	// Clear progress lines (both lines to be safe)
	fmt.Print("\r\033[K\033[1A\033[K\n")

	// Restore logging
	log.SetOutput(logOutput)

	// Send any remaining URLs for deletion
	if *deleteFromDB && !*dryRun {
		urlsToDeleteMu.Lock()
		if len(urlsToDelete) > 0 {
			batchCopy := make([]string, len(urlsToDelete))
			copy(batchCopy, urlsToDelete)
			deletionChan <- batchCopy
			urlsToDelete = urlsToDelete[:0]
		}
		urlsToDeleteMu.Unlock()

		// Close deletion channel and wait for deletion worker to finish
		close(deletionChan)
		deletionWg.Wait()

		log.Printf("\n✓ Deleted %d URLs from database (across 3 tables)", cleanupStats.DeletedFromDB.Load())
		log.Println("  Note: ClickHouse mutations are asynchronous. Use OPTIMIZE TABLE to finalize.")

		// Verify deletions
		log.Println("\n🔍 Verifying deletions...")
		tables := []string{*table, "hard_iocs", "llm_extracted"}
		for _, tbl := range tables {
			// Check a sample of deleted URLs
			deletedURLsMu.Lock()
			sampleSize := 10
			if len(deletedURLsList) < sampleSize {
				sampleSize = len(deletedURLsList)
			}
			if sampleSize > 0 {
				sampleURLs := deletedURLsList[:sampleSize]
				deletedURLsMu.Unlock()

				query := fmt.Sprintf("SELECT count() FROM %s WHERE url IN (?)", tbl)
				verifyCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				var remainingCount uint64
				row := rawStore.QueryRow(verifyCtx, query, sampleURLs)
				err := row.Scan(&remainingCount)
				cancel()

				if err != nil {
					log.Printf("  ⚠️  Could not verify table %s: %v", tbl, err)
				} else if remainingCount > 0 {
					log.Printf("  ⚠️  Table %s: %d URLs still present (mutations pending)", tbl, remainingCount)
				} else {
					log.Printf("  ✓ Table %s: Sample verified deleted", tbl)
				}
			} else {
				deletedURLsMu.Unlock()
			}
		}

		// Save deleted URLs to file
		deletedURLsMu.Lock()
		if len(deletedURLsList) > 0 {
			filename := fmt.Sprintf("deleted_urls_%s.txt", time.Now().Format("20060102_150405"))
			file, err := os.Create(filename)
			if err != nil {
				log.Printf("\n⚠️  Could not create deleted URLs file: %v", err)
			} else {
				defer file.Close()
				for _, url := range deletedURLsList {
					fmt.Fprintln(file, url)
				}
				log.Printf("\n💾 Saved deleted URLs to: %s", filename)
			}
		}
		deletedURLsMu.Unlock()
	}

	// Final statistics
	elapsed := time.Since(startTime)
	totalProcessed := int(cleanupStats.TotalProcessed.Load())
	passedFilters := int(cleanupStats.PassedFilters.Load())
	droppedNoKeywords := int(cleanupStats.DroppedNoKeywords.Load())
	droppedHazmat := int(cleanupStats.DroppedHazmat.Load())
	droppedDuplicate := int(cleanupStats.DroppedDuplicate.Load())
	simhashesUpdated := int(cleanupStats.SimhashesUpdated.Load())
	deletedFromDB := int(cleanupStats.DeletedFromDB.Load())
	errors := int(cleanupStats.Errors.Load())

	log.Printf("\n%s", strings.Repeat("=", 60))
	log.Println("✓ CLEANUP COMPLETED")
	log.Printf("%s", strings.Repeat("=", 60))
	log.Printf("Total Processed:       %d", totalProcessed)
	log.Printf("Passed Filters:        %d (%.1f%%)", passedFilters,
		float64(passedFilters)/float64(totalProcessed)*100)
	log.Printf("Dropped (no keywords): %d", droppedNoKeywords)
	log.Printf("Dropped (hazmat):      %d", droppedHazmat)
	log.Printf("Dropped (duplicate):   %d", droppedDuplicate)
	log.Printf("Simhashes Updated:     %d", simhashesUpdated)
	log.Printf("Deleted from DB:       %d", deletedFromDB)
	log.Printf("Errors:                %d", errors)
	log.Printf("Elapsed Time:          %v", elapsed.Round(time.Second))
	log.Printf("Processing Rate:       %.1f urls/sec", float64(totalProcessed)/elapsed.Seconds())

	if *dryRun {
		log.Println("\n🔍 This was a DRY RUN - no changes were made")
		log.Println("Run without --dry-run flag to apply changes")
		if *deleteFromDB {
			droppedTotal := droppedNoKeywords + droppedHazmat + droppedDuplicate
			log.Printf("With --delete-from-db, would delete %d URLs from tables: %s, hard_iocs, llm_extracted", droppedTotal, *table)
		}
	} else {
		log.Println("\n✓ Database cleanup and simhash update complete!")
		log.Printf("Filtered URLs are stored in Redis set: set:filtered_out")
		if *deleteFromDB && deletedFromDB > 0 {
			log.Printf("\n⚠️  IMPORTANT: ClickHouse mutations are asynchronous.")
			log.Printf("Run these to finalize deletions:")
			log.Printf("  OPTIMIZE TABLE %s FINAL;", *table)
			log.Printf("  OPTIMIZE TABLE hard_iocs FINAL;")
			log.Printf("  OPTIMIZE TABLE llm_extracted FINAL;")
		}
	}
}
