package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/extractor"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
	"github.com/kyree/darkweb-intel-pipeline/internal/translator"
)

// Extractor Worker: Pulls translated data from ClickHouse, extracts intelligence, discovers new URLs

func main() {
	log.Println("=== Extractor Worker ===")

	// Create context with cancellation for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	redisURL := config.GetEnv("REDIS_URL", "redis://localhost:6379")
	clickhouseDSN := os.Getenv("CLICKHOUSE_DSN")
	if clickhouseDSN == "" {
		log.Fatal("CLICKHOUSE_DSN environment variable is required")
	}
	translationsTable := config.GetEnv("CLICKHOUSE_TRANSLATIONS_TABLE", "post_translations_libre")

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

	// Create extraction service
	service := extractor.NewService()

	log.Println("Worker ready. Waiting for URLs to extract...")

	processedCount := 0

	// Main worker loop
	for {
		// Pop URL from extract queue
		var jobData struct {
			URL string `json:"url"`
		}

		found, err := queueClient.PopJSON(queue.QueueFilesToExtract, 5*time.Second, &jobData)
		if err != nil {
			log.Printf("Error popping from queue: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}

		if !found {
			// Queue empty, show stats and wait
			if processedCount > 0 && processedCount%10 == 0 {
				stats, _ := queueClient.GetStats()
				log.Printf("Idle. Processed: %d | Queue stats: %v", processedCount, stats)
			}
			continue
		}

		log.Printf("Extracting intelligence from: %s", jobData.URL)

		// Fetch translated posts from ClickHouse
		var translatedRows []translator.PostTranslationRow
		readCtx, cancelRead := context.WithTimeout(ctx, 10*time.Second)
		err = store.Select(readCtx, &translatedRows, "SELECT * FROM "+translationsTable+" WHERE url = ? ORDER BY post_date", jobData.URL)
		cancelRead()

		if err != nil {
			log.Printf("  Error fetching translated posts from DB: %v", err)
			continue
		}

		if len(translatedRows) == 0 {
			log.Printf("  No translated posts found for URL: %s", jobData.URL)
			continue
		}

		// Convert to TranslatedData structure
		threadsMap := map[string]*translator.TranslatedThread{}
		for _, row := range translatedRows {
			if threadsMap[row.TranslatedThreadTitle] == nil {
				threadsMap[row.TranslatedThreadTitle] = &translator.TranslatedThread{
					Title:           row.TranslatedThreadTitle,
					TitleTranslated: row.TranslatedThreadTitle,
					ForumPath:       row.ForumPath,
					Posts:           []translator.TranslatedPost{},
				}
			}
			
			post := translator.TranslatedPost{
				ID:             row.PostID,
				Author:         row.Author,
				ParsedDate:     row.PostDate,
				Text:           "", // We don't store original text in translations table
				TextTranslated: row.TranslatedTextContent,
			}
			threadsMap[row.TranslatedThreadTitle].Posts = append(threadsMap[row.TranslatedThreadTitle].Posts, post)
		}

		var threads []translator.TranslatedThread
		for _, thread := range threadsMap {
			threads = append(threads, *thread)
		}

		translatedData := translator.TranslatedData{
			TranslatedAt: time.Now(),
			SourceFile:   "clickhouse:" + translationsTable,
			Threads:      threads,
		}

		// Extract intelligence
		extracted := service.ExtractFromTranslatedData(&translatedData, jobData.URL)

		// Statistics
		totalProviders := 0
		totalContacts := 0
		totalPricing := 0
		highThreat := 0

		for _, thread := range extracted.Threads {
			if thread.ServiceProvider != nil {
				totalProviders++
				totalContacts += len(thread.ServiceProvider.Contacts)
				totalPricing += len(thread.ServiceProvider.Pricing)
			}
			if thread.ThreatLevel == "high" {
				highThreat++
			}
		}

		log.Printf("  ✓ Extracted %d threads, %d providers, %d contacts, %d high-threat", 
			len(extracted.Threads), totalProviders, totalContacts, highThreat)

		// Discover new URLs from contacts and push to crawl queue
		newURLs := 0
		for _, thread := range extracted.Threads {
			if thread.ServiceProvider != nil {
				for _, contact := range thread.ServiceProvider.Contacts {
					if contact.Type == "onion" || contact.Type == "url" {
						// Add discovered URL to crawl queue for recursive discovery
						added, _ := queueClient.PushUnique(
							queue.QueueURLsToCrawl,
							queue.SetQueuedCrawlURLs,
							map[string]interface{}{
								"url":   contact.Value,
								"depth": 0, // Start fresh discovery
							},
							contact.Value,
						)
						if added {
							newURLs++
						}
					}
				}
			}

			// Also check supporting posts
			for _, post := range thread.SupportingPosts {
				for _, contact := range post.Contacts {
					if contact.Type == "onion" || contact.Type == "url" {
						added, _ := queueClient.PushUnique(
							queue.QueueURLsToCrawl,
							queue.SetQueuedCrawlURLs,
							map[string]interface{}{
								"url":   contact.Value,
								"depth": 0,
							},
							contact.Value,
						)
						if added {
							newURLs++
						}
					}
				}
			}
		}

		if newURLs > 0 {
			log.Printf("  ✓ Discovered %d new URLs for crawling", newURLs)
		}

		processedCount++
	}
}