package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/filter"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
)

func main() {
	log.Println("=== Requeue Failed LLM Analysis URLs ===")
	log.Println("This tool identifies URLs that were queued for LLM analysis but failed")
	log.Println("processing (likely due to timeouts), and re-adds them to the queue.")
	log.Println()

	// Command line flags
	dryRun := flag.Bool("dry-run", false, "Preview URLs to requeue without making changes")
	limit := flag.Int("limit", 0, "Maximum number of URLs to requeue (0 = no limit)")
	applyFilters := flag.Bool("apply-filters", true, "Apply filter pipeline before requeuing (recommended)")
	flag.Parse()

	// Environment variables
	redisURL := config.GetEnv("REDIS_URL", "redis://localhost:6379")
	clickhouseDSN, err := config.GetRequiredEnv("CLICKHOUSE_DSN")
	if err != nil {
		log.Fatal(err)
	}
	llmTable := config.GetEnv("CLICKHOUSE_LLM_TABLE", "llm_extracted")
	hardIOCsTable := config.GetEnv("CLICKHOUSE_HARD_IOCS_TABLE", "hard_iocs")

	ctx := context.Background()

	// Connect to Redis
	log.Println("Connecting to Redis...")
	queueClient, err := queue.NewClientWithRetry(redisURL, 10, 2*time.Second)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()

	redisClient := queueClient.GetRedisClient()

	// Connect to ClickHouse
	log.Println("Connecting to ClickHouse...")
	store, err := rawstore.NewClickHouseStore(clickhouseDSN)
	if err != nil {
		log.Fatalf("Failed to connect to ClickHouse: %v", err)
	}
	defer store.Close()

	// Initialize filter service if enabled
	var filterService *filter.FilterService
	if *applyFilters {
		log.Println("\nInitializing filter pipeline...")
		cfg := config.Load()
		requeueSimhashKey := config.GetEnv("REQUEUE_FILTER_SIMHASH_SET_KEY", "requeue:simhash")
		redisAdapter := filter.NewRedisAdapterWithSimhashKey(redisClient, requeueSimhashKey)
		fileLoader := filter.NewOSFileLoader()

		// Load critical keywords from file
		criticalKeywords, err := config.LoadKeywordsFromFile(cfg.Filter.CriticalKeywordsFile)
		if err != nil {
			log.Fatalf("Failed to load critical keywords from %s: %v", cfg.Filter.CriticalKeywordsFile, err)
		}
		log.Printf("  Loaded %d critical keywords", len(criticalKeywords))

		filterService, err = filter.NewFilterService(redisAdapter, filter.Config{
			HazmatFilePath:     cfg.Filter.HazmatFilePath,
			DynamicKeywordsKey: cfg.Filter.DynamicKeywordsKey,
			CriticalKeywords:   criticalKeywords,
			SimhashTTL:         cfg.Filter.SimhashTTL,
		}, fileLoader)
		if err != nil {
			log.Fatalf("Failed to initialize filter service: %v", err)
		}
		log.Println("  ✓ Filter service initialized")
		log.Printf("  Requeue dedup key: %s", requeueSimhashKey)
		stats := filterService.Stats()
		log.Printf("  Filter stats: hazmat_terms=%d, keywords=%d", stats["hazmat_terms_loaded"], stats["keyword_count"])
	} else {
		log.Println("\n⚠ Warning: Filter pipeline disabled - will requeue URLs without validation")
	}

	// Step 1: Get all URLs that were queued for LLM processing
	log.Printf("\nStep 1: Fetching URLs from %s...", queue.SetLLMQueued)
	llmQueued, err := redisClient.SMembers(ctx, queue.SetLLMQueued).Result()
	if err != nil {
		log.Fatalf("Failed to fetch %s: %v", queue.SetLLMQueued, err)
	}
	log.Printf("  Found %d URLs in %s", len(llmQueued), queue.SetLLMQueued)

	if len(llmQueued) == 0 {
		log.Printf("\n✓ No URLs in %s - nothing to requeue", queue.SetLLMQueued)
		return
	}

	// Step 2: Get URLs that were successfully analyzed (have records in llm_extracted)
	log.Println("\nStep 2: Fetching successfully analyzed URLs from ClickHouse...")
	query := fmt.Sprintf("SELECT DISTINCT url FROM %s", llmTable)
	conn := store.GetConn()

	rows, err := conn.Query(ctx, query)
	if err != nil {
		log.Fatalf("Failed to query ClickHouse: %v", err)
	}

	successfulURLs := make(map[string]bool)
	for rows.Next() {
		var url string
		if err := rows.Scan(&url); err != nil {
			log.Fatalf("Failed to scan row: %v", err)
		}
		successfulURLs[url] = true
	}
	rows.Close()
	log.Printf("  Found %d URLs with successful LLM extractions", len(successfulURLs))

	// Step 3: Get URLs that were explicitly processed/rejected (in set:llm_processed)
	log.Println("\nStep 3: Fetching explicitly processed/rejected URLs...")
	processedURLs, err := redisClient.SMembers(ctx, queue.SetLLMProcessed).Result()
	if err != nil {
		log.Fatalf("Failed to fetch %s: %v", queue.SetLLMProcessed, err)
	}
	processedSet := make(map[string]bool)
	for _, url := range processedURLs {
		processedSet[url] = true
	}
	log.Printf("  Found %d URLs in %s", len(processedURLs), queue.SetLLMProcessed)

	// Step 4: Get threat scores from hard_iocs table for priority ordering
	log.Println("\nStep 4: Fetching threat scores from hard_iocs...")

	// Build safe SQL with proper escaping
	urlList := make([]string, len(llmQueued))
	for i, url := range llmQueued {
		urlList[i] = "'" + strings.ReplaceAll(url, "'", "''") + "'"
	}
	urlsSQL := strings.Join(urlList, ",")

	scoreQuery := fmt.Sprintf(`
		SELECT url, argMax(total_score, extracted_at) as score
		FROM %s
		WHERE url IN (%s)
		GROUP BY url
	`, hardIOCsTable, urlsSQL)

	rows, err = conn.Query(ctx, scoreQuery)
	if err != nil {
		log.Printf("  Warning: Failed to fetch scores: %v (will use default score)", err)
	}

	urlScores := make(map[string]float64)
	if err == nil {
		for rows.Next() {
			var url string
			var score float64
			if err := rows.Scan(&url, &score); err != nil {
				log.Printf("  Warning: Failed to scan score row: %v", err)
				continue
			}
			urlScores[url] = score
		}
		rows.Close()
		log.Printf("  Found scores for %d URLs", len(urlScores))
	}

	// Step 5: Identify URLs to requeue
	log.Println("\nStep 5: Identifying URLs to requeue...")
	var toRequeue []string
	for _, url := range llmQueued {
		// Skip if successfully analyzed
		if successfulURLs[url] {
			continue
		}

		// Skip if explicitly processed/rejected
		if processedSet[url] {
			continue
		}

		toRequeue = append(toRequeue, url)
	}

	log.Printf("  Identified %d URLs that need to be requeued:", len(toRequeue))
	log.Printf("    - %d were successfully analyzed (skipped)", len(successfulURLs))
	log.Printf("    - %d were explicitly rejected by filters/LLM (skipped)", len(processedSet)-len(successfulURLs))
	log.Printf("    - %d failed processing and need retry", len(toRequeue))

	if len(toRequeue) == 0 {
		log.Println("\n✓ No URLs need to be requeued")
		return
	}

	// Apply limit if specified
	if *limit > 0 && len(toRequeue) > *limit {
		log.Printf("\nApplying limit: will requeue only first %d URLs", *limit)
		toRequeue = toRequeue[:*limit]
	}

	// Step 6: Preview or requeue
	if *dryRun {
		log.Println("\n=== DRY RUN - Analyzing URLs ===")

		if !*applyFilters {
			// Simple preview without filtering
			displayCount := 20
			if len(toRequeue) < displayCount {
				displayCount = len(toRequeue)
			}
			for i := 0; i < displayCount; i++ {
				url := toRequeue[i]
				score := urlScores[url]
				if score == 0 {
					score = 50.0
				}
				log.Printf("  [%d] %s (score: %.0f)", i+1, url, score)
			}
			if len(toRequeue) > displayCount {
				log.Printf("  ... and %d more URLs", len(toRequeue)-displayCount)
			}
		} else {
			// Preview with filtering
			log.Println("Applying filters to sample URLs...")
			willRequeue := 0
			willFilter := 0
			rawTableName := config.GetEnv("CLICKHOUSE_RAW_TABLE", "raw")

			sampleSize := 50
			if len(toRequeue) < sampleSize {
				sampleSize = len(toRequeue)
			}

			for i := 0; i < sampleSize; i++ {
				url := toRequeue[i]

				// Fetch and filter
				content, err := store.GetByURL(ctx, rawTableName, url)
				if err != nil || content == "" {
					willFilter++
					log.Printf("  [%d] SKIP (no content): %s", i+1, url)
					continue
				}

				filterResult := filterService.Evaluate(ctx, content)
				if !filterResult.ShouldProcess {
					willFilter++
					log.Printf("  [%d] FILTER (%s): %s", i+1, filterResult.DropReason, url)
				} else {
					willRequeue++
					log.Printf("  [%d] OK: %s", i+1, url)
				}
			}

			log.Printf("\n  Sample results (first %d URLs):", sampleSize)
			log.Printf("    - Would requeue: %d", willRequeue)
			log.Printf("    - Would filter: %d", willFilter)
			if len(toRequeue) > sampleSize {
				log.Printf("    - Not checked: %d", len(toRequeue)-sampleSize)
			}
		}

		log.Println("\nRun without --dry-run to actually process these URLs")
		return
	}

	// Step 7: Requeue URLs (with optional filtering)
	log.Println("\n=== Requeuing URLs ===")
	if *applyFilters {
		log.Println("Filters enabled - checking each URL before requeue")
	}

	requeued := 0
	failed := 0
	filtered := 0
	dedupReset := 0
	skippedByDedup := 0
	rawTableName := config.GetEnv("CLICKHOUSE_RAW_TABLE", "raw")

	for i, url := range toRequeue {
		score := urlScores[url]
		if score == 0 {
			score = 50.0 // Default score if not found
		}

		// Apply filters if enabled
		if *applyFilters && filterService != nil {
			// Fetch content from ClickHouse
			content, err := store.GetByURL(ctx, rawTableName, url)
			if err != nil || content == "" {
				log.Printf("  [%d/%d] Skipping %s: no content in database", i+1, len(toRequeue), url)
				filtered++
				continue
			}

			// Apply filter pipeline
			filterResult := filterService.Evaluate(ctx, content)
			if !filterResult.ShouldProcess {
				filtered++
				if (i+1)%100 == 0 || (i < 100 && filtered < 20) {
					log.Printf("  [%d/%d] Filtered %s: %s", i+1, len(toRequeue), url, filterResult.DropReason)
				}
				// Remove from llm queued set since it should not have been queued
				redisClient.SRem(ctx, queue.SetLLMQueued, url)
				continue
			}
		}

		// Use PushWithPriority which prevents duplicate entries
		// IMPORTANT: these URLs come from set:llm_queued and failed previously,
		// so remove the old dedup marker first to allow true requeue.
		if removed, remErr := redisClient.SRem(ctx, queue.SetLLMQueued, url).Result(); remErr != nil {
			log.Printf("  [%d/%d] Failed to reset dedup marker for %s: %v", i+1, len(toRequeue), url, remErr)
			failed++
			continue
		} else if removed > 0 {
			dedupReset++
		}

		added, err := queueClient.PushWithPriority(queue.QueueRawToLLM, queue.SetLLMQueued, struct {
			URL string `json:"url"`
		}{URL: url}, url, score)

		if err != nil {
			log.Printf("  [%d/%d] Failed to requeue %s: %v", i+1, len(toRequeue), url, err)
			failed++
		} else if !added {
			skippedByDedup++
			if (i+1)%100 == 0 {
				log.Printf("  Progress: %d/%d processed (%d requeued, %d filtered, %d skipped by dedup)", i+1, len(toRequeue), requeued, filtered, skippedByDedup)
			}
		} else {
			requeued++
			if (i+1)%100 == 0 || i == len(toRequeue)-1 {
				log.Printf("  Progress: %d/%d processed (%d requeued, %d filtered, %d skipped by dedup)", i+1, len(toRequeue), requeued, filtered, skippedByDedup)
			}
		}

		// Small delay to avoid overwhelming Redis/ClickHouse
		if i > 0 && i%100 == 0 {
			time.Sleep(100 * time.Millisecond)
		}
	}

	log.Println("\n=== Summary ===")
	log.Printf("Successfully requeued: %d URLs", requeued)
	log.Printf("Dedup markers reset in %s: %d", queue.SetLLMQueued, dedupReset)
	if *applyFilters {
		log.Printf("Filtered out (hazmat/duplicates/no keywords): %d URLs", filtered)
	}
	if skippedByDedup > 0 {
		log.Printf("Skipped by dedup despite reset: %d URLs", skippedByDedup)
	}
	if failed > 0 {
		log.Printf("Failed to requeue: %d URLs", failed)
	}
	log.Println("\n✓ Done. The llmparser service will now retry these URLs.")
	log.Println("  Monitor with: docker compose logs -f llmparser")
}
