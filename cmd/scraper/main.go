package main

import (
	"io"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
	"github.com/kyree/darkweb-intel-pipeline/internal/scraper"
	"github.com/kyree/darkweb-intel-pipeline/internal/torhttp"
)

// Scraper Worker: Pulls URLs from queue, scrapes content, saves to files, pushes to parse queue

func main() {
	log.Println("=== Scraper Worker ===")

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
	timeout, _ := time.ParseDuration(getEnv("SCRAPER_TIMEOUT", "60s"))
	torClient, err := torhttp.NewTorHTTPClient(torhttp.ClientConfig{
		SocksHost: torHost,
		SocksPort: torPort,
		UserAgent: "Mozilla/5.0 (Windows NT 10.0; rv:91.0) Gecko/20100101 Firefox/91.0",
		Timeout:   timeout,
	})
	if err != nil {
		log.Fatalf("Failed to create Tor client: %v", err)
	}

	// Create file store
	store, err := rawstore.NewFileStore(outputDir)
	if err != nil {
		log.Fatalf("Failed to create file store: %v", err)
	}

	log.Printf("Worker ready. Waiting for URLs to scrape...")

	processedCount := 0

	// Main worker loop
	for {
		// Pop URL from scrape queue
		var urlData struct {
			URL  string `json:"url"`
			Type string `json:"type"`
		}

		found, err := queueClient.PopJSON(queue.QueueURLsToScrape, 5*time.Second, &urlData)
		if err != nil {
			log.Printf("Error popping from queue: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}

		if !found {
			// Queue empty, show stats periodically
			if processedCount > 0 && processedCount%10 == 0 {
				stats, _ := queueClient.GetStats()
				log.Printf("Idle. Processed: %d | Queue stats: %v", processedCount, stats)
			}
			continue
		}

		log.Printf("Scraping: %s", urlData.URL)

		// Scrape the page
		resp, err := torClient.Get(urlData.URL)
		if err != nil {
			log.Printf("  Warning: Failed to fetch: %v", err)
			continue
		}

		// Read body
		bodyBytes, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			log.Printf("  Warning: Failed to read body: %v", err)
			continue
		}

		body := string(bodyBytes)

		// Save to file as RawDocument
		doc := scraper.RawDocument{
			ScrapedAt: time.Now(),
			Results: []scraper.Result{
				{
					URL:        urlData.URL,
					FetchedAt:  time.Now(),
					StatusCode: resp.StatusCode,
					Body:       body,
				},
			},
		}
		filename, err := store.Save(doc)
		if err != nil {
			log.Printf("  Error saving: %v", err)
			continue
		}

		log.Printf("  ✓ Saved to %s (%d bytes)", filename, len(body))

		// Push filename to parse queue
		queueClient.PushUnique(
			queue.QueueFilesToParse,
			queue.SetProcessedFiles,
			map[string]string{
				"filename": filename,
				"url":      urlData.URL,
			},
			filename,
		)

		processedCount++
	}
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
