package main

import (
	"log"
	"os"
	"strconv"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/crawler"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
	"github.com/kyree/darkweb-intel-pipeline/internal/scraper"
	"github.com/kyree/darkweb-intel-pipeline/internal/torhttp"
)

// Crawler Worker: Fetches URLs, discovers links, saves HTML, and queues files for parsing

func main() {
	log.Println("=== Crawler Worker ===")

	redisURL := getEnv("REDIS_URL", "redis://localhost:6379")
	torHost := getEnv("TOR_SOCKS_HOST", "tor")
	torPortStr := getEnv("TOR_SOCKS_PORT", "9050")
	torPort, _ := strconv.Atoi(torPortStr)
	outputDir := getEnv("OUTPUT_DIR", "data/raw")

	// Connect to Redis queue
	queueClient, err := queue.NewClient(redisURL)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()

	// Create Tor HTTP client
	torClient, err := torhttp.NewTorHTTPClient(torhttp.ClientConfig{
		SocksHost: torHost,
		SocksPort: torPort,
		UserAgent: "Mozilla/5.0 (Windows NT 10.0; rv:91.0) Gecko/20100101 Firefox/91.0",
		Timeout:   60 * time.Second,
	})
	if err != nil {
		log.Fatalf("Failed to create Tor client: %v", err)
	}

	// Configure crawler
	cfg := crawler.CrawlConfig{
		MaxDepth:       2,     // Crawl depth per URL
		MaxPages:       20,    // Max pages to crawl per job
		SameDomainOnly: false, // Follow all .onion links
	}

	// Create crawler service
	service := crawler.NewService("", torClient, cfg)

	// Create file store for saving raw HTML
	store, err := rawstore.NewFileStore(outputDir)
	if err != nil {
		log.Fatalf("Failed to create file store: %v", err)
	}

	log.Printf("Worker ready. Waiting for URLs to crawl...")
	log.Printf("Config: max_depth=%d, max_pages=%d\n", cfg.MaxDepth, cfg.MaxPages)

	processedCount := 0

	// Main worker loop
	for {
		// Pop URL from crawl queue
		var urlData struct {
			URL   string `json:"url"`
			Depth int    `json:"depth"`
		}

		found, err := queueClient.PopJSON(queue.QueueURLsToCrawl, 5*time.Second, &urlData)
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

		log.Printf("Crawling [depth=%d]: %s", urlData.Depth, urlData.URL)

		// Crawl the URL and discover links (also returns the fetched HTML)
		result, err := service.CrawlSingleURL(urlData.URL, urlData.Depth)
		if err != nil {
			log.Printf("  Warning: Crawl failed: %v", err)
			continue
		}

		// Save the fetched HTML immediately (avoid re-fetching later)
		doc := scraper.RawDocument{
			ScrapedAt: time.Now(),
			Results: []scraper.Result{
				{
					URL:        urlData.URL,
					FetchedAt:  time.Now(),
					StatusCode: result.StatusCode,
					Body:       result.HTMLContent,
				},
			},
		}
		filename, err := store.Save(doc)
		if err != nil {
			log.Printf("  Warning: Failed to save HTML: %v", err)
			// Continue anyway - we still discovered links
		} else {
			log.Printf("  ✓ Saved HTML to %s (%d bytes)", filename, len(result.HTMLContent))
			
			// Push filename directly to parse queue (skip scraper)
			queueClient.PushUnique(
				queue.QueueFilesToParse,
				queue.SetProcessedFiles,
				map[string]string{
					"filename": filename,
					"url":      urlData.URL,
				},
				filename,
			)
		}

		log.Printf("  ✓ Discovered %d links", len(result.DiscoveredTargets))

		// Queue discovered URLs for crawling (deduplicated using seen set)
		newCrawlURLs := 0
		for _, target := range result.DiscoveredTargets {
			// Check if URL has been seen before (in seen set)
			alreadySeen, err := queueClient.IsInSet(queue.SetCrawledURLs, target.URL)
			if err != nil {
				log.Printf("  Error checking seen set: %v", err)
				continue
			}

			// Skip if already seen
			if alreadySeen {
				continue
			}

			// Mark as seen immediately (before queuing)
			_, err = queueClient.AddToSet(queue.SetCrawledURLs, target.URL)
			if err != nil {
				log.Printf("  Error adding to seen set: %v", err)
				continue
			}

			// Add to crawl queue for recursive discovery (within depth limit)
			// NOTE: We no longer push to scrape queue - HTML is saved during crawl
			if target.Depth <= cfg.MaxDepth {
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
		}

		log.Printf("  ✓ Queued %d new URLs for crawling", newCrawlURLs)
		processedCount++
	}
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
