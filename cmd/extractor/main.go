package main

import (
	"log"
	"os"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/extractor"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
)

// Extractor Worker: Pulls translated files from queue, extracts intelligence, saves extracted data, discovers new URLs

func main() {
	log.Println("=== Extractor Worker ===")

	redisURL := getEnv("REDIS_URL", "redis://localhost:6379")
	outputDir := getEnv("OUTPUT_DIR", "data/extracted")

	// Connect to Redis
	queueClient, err := queue.NewClient(redisURL)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()

	// Create extraction service
	service := extractor.NewService()

	log.Println("Worker ready. Waiting for files to extract...")

	processedCount := 0

	// Main worker loop
	for {
		// Pop filename from extract queue
		var fileData struct {
			Filename string `json:"filename"`
			URL      string `json:"url"`
		}

		found, err := queueClient.PopJSON(queue.QueueFilesToExtract, 5*time.Second, &fileData)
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

		log.Printf("Extracting: %s", fileData.Filename)
	// Extract intelligence
		log.Printf("Extracting: %s", fileData.Filename)

		// Extract intelligence from file
		extracted, err := service.ExtractFromFile(fileData.Filename)
		if err != nil {
			log.Printf("  Error extracting: %v", err)
			continue
		}

		// Generate output filename
		timestamp := time.Now().Format("20060102150405")
		outputFile := outputDir + "/extracted_" + timestamp + ".json"

		// Save extracted data
		if err := service.SaveExtractedData(extracted, outputFile); err != nil {
			log.Printf("  Error saving: %v", err)
			continue
		}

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

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}