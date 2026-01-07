package main

import (
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/extractor"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
)

// Extractor Worker: Pulls files from queue, extracts intelligence, discovers new URLs

func main() {
	log.Println("=== Extractor Worker ===")

	redisURL := getEnv("REDIS_URL", "redis://localhost:6379")
	inputDir := getEnv("INPUT_DIR", "data/translated")
	outputDir := getEnv("OUTPUT_DIR", "data/extracted")

	// Connect to Redis
	queueClient, err := queue.NewClient(redisURL)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()

	log.Printf("Worker ready. Waiting for files to extract...")

	processedCount := 0

	for {
		// Pop file from extract queue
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
			continue
		}

		log.Printf("Extracting: %s", fileData.Filename)

		// Extract
		service := extractor.NewService(inputDir, outputDir)
		result, err := service.ExtractFile(filepath.Join(inputDir, filepath.Base(fileData.Filename)))
		if err != nil {
			log.Printf("  Error extracting: %v", err)
			continue
		}

		log.Printf("  ✓ Extracted %d threads → %s", len(result.ExtractedData.Threads), result.OutputFile)

		// Discover new .onion URLs from extracted data
		newURLs := 0
		for _, thread := range result.ExtractedData.Threads {
			if thread.ServiceProvider != nil {
				for _, contact := range thread.ServiceProvider.Contacts {
					if contact.Type == "onion" || contact.Type == "url" {
						// Add to scrape queue (deduplicated)
						addedToScrape, _ := queueClient.PushUnique(
							queue.QueueURLsToScrape,
							queue.SetProcessedURLs,
							map[string]string{"url": contact.Value, "type": "discovered"},
							contact.Value,
						)
						if addedToScrape {
							newURLs++
							
							// Also add to crawl queue for link discovery (deduplicated)
							queueClient.PushUnique(
								queue.QueueURLsToCrawl,
								queue.SetCrawledURLs,
								map[string]interface{}{
									"url":   contact.Value,
									"depth": 0,
								},
								contact.Value,
							)
						}
					}
				}
			}
			
			// Also check supporting posts for contacts
			for _, post := range thread.SupportingPosts {
				for _, contact := range post.Contacts {
					if contact.Type == "onion" || contact.Type == "url" {
						addedToScrape, _ := queueClient.PushUnique(
							queue.QueueURLsToScrape,
							queue.SetProcessedURLs,
							map[string]string{"url": contact.Value, "type": "discovered"},
							contact.Value,
						)
						if addedToScrape {
							newURLs++
							
							queueClient.PushUnique(
								queue.QueueURLsToCrawl,
								queue.SetCrawledURLs,
								map[string]interface{}{
									"url":   contact.Value,
									"depth": 0,
								},
								contact.Value,
							)
						}
					}
				}
			}
		}

		if newURLs > 0 {
			log.Printf("  ✓ Discovered %d new URLs", newURLs)
		}

		// Push to analyze queue
		queueClient.Push(queue.QueueFilesToAnalyze, map[string]string{
			"filename": result.OutputFile,
			"url":      fileData.URL,
		})

		processedCount++
	}
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
