package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
	"github.com/kyree/darkweb-intel-pipeline/internal/scraper"
	"github.com/kyree/darkweb-intel-pipeline/internal/torhttp"
)

// Zone A: Tor Scraper
//
// This service runs in a high-risk environment with Tor access.
// It's intentionally simple and "dumb":
// - Read URLs from a file
// - Fetch each page over Tor using a worker pool
// - Save raw HTML/text responses to JSON files
// - No parsing, no JavaScript, no complex logic
//
// Design rationale:
// - Worker pool pattern allows concurrent scraping with bounded parallelism
// - Single shared HTTP client reduces overhead of SOCKS5 connection setup
// - Results are collected in memory then written as a single JSON document
// - Separation from extraction logic means this can run in total network isolation

func main() {
	log.Println("=== Dark Web Scraper (Zone A) ===")

	// Load configuration from environment
	cfg := config.Load()
	log.Printf("Config: Workers=%d, Timeout=%v, Input=%s, Output=%s",
		cfg.Scraper.Workers, cfg.Scraper.Timeout, cfg.Scraper.InputFile, cfg.Scraper.OutputDir)
	log.Printf("Tor: SOCKS5 at %s:%d", cfg.Tor.SocksHost, cfg.Tor.SocksPort)

	// Read target URLs from file
	urls, err := readTargets(cfg.Scraper.InputFile)
	if err != nil {
		log.Fatalf("Failed to read targets: %v", err)
	}
	log.Printf("Loaded %d target URLs", len(urls))

	if len(urls) == 0 {
		log.Fatalf("No URLs to scrape. Please add URLs to %s", cfg.Scraper.InputFile)
	}

	// Create Tor-enabled HTTP client
	client, err := torhttp.NewTorHTTPClient(torhttp.ClientConfig{
		SocksHost: cfg.Tor.SocksHost,
		SocksPort: cfg.Tor.SocksPort,
		UserAgent: cfg.Tor.UserAgent,
		Timeout:   cfg.Scraper.Timeout,
	})
	if err != nil {
		log.Fatalf("Failed to create Tor HTTP client: %v", err)
	}
	log.Println("Tor HTTP client initialized")

	// Create file store for saving results
	store, err := rawstore.NewFileStore(cfg.Scraper.OutputDir)
	if err != nil {
		log.Fatalf("Failed to create file store: %v", err)
	}

	// Create worker pool
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	jobs := make(chan scraper.Job, len(urls))
	results := make(chan scraper.Result, len(urls))

	// Start workers (use min of configured workers and number of URLs)
	numWorkers := cfg.Scraper.Workers
	if len(urls) < numWorkers {
		numWorkers = len(urls)
	}

	var wg sync.WaitGroup
	for i := 1; i <= numWorkers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			scraper.Worker(ctx, id, client, cfg.Tor.UserAgent, jobs, results)
		}(i)
	}

	log.Printf("Started %d workers", numWorkers)

	// Send jobs to workers
	for _, url := range urls {
		jobs <- scraper.Job{URL: url}
	}
	close(jobs) // No more jobs will be sent

	log.Println("All jobs dispatched, waiting for workers to complete...")

	// Collect results in a separate goroutine
	collectedResults := make([]scraper.Result, 0, len(urls))
	done := make(chan struct{})

	go func() {
		for i := 0; i < len(urls); i++ {
			result := <-results
			collectedResults = append(collectedResults, result)

			if result.Error != "" {
				log.Printf("✗ %s - Error: %s", result.URL, result.Error)
			} else {
				log.Printf("✓ %s - Status: %d, Size: %d bytes",
					result.URL, result.StatusCode, len(result.Body))
			}
		}
		close(done)
	}()

	// Wait for all results to be collected
	<-done

	// Wait for workers to finish
	wg.Wait()
	log.Println("All workers finished")

	// Save results to disk
	doc := scraper.RawDocument{
		ScrapedAt: time.Now(),
		Results:   collectedResults,
	}

	filepath, err := store.Save(doc)
	if err != nil {
		log.Fatalf("Failed to save results: %v", err)
	}

	log.Printf("✓ Results saved to: %s", filepath)
	log.Printf("Summary: %d URLs scraped, %d successful, %d errors",
		len(collectedResults), countSuccessful(collectedResults), countErrors(collectedResults))
}

// readTargets reads URLs from a file (one per line, # for comments).
func readTargets(filename string) ([]string, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	var urls []string
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := scanner.Text()
		// Skip empty lines and comments
		if line == "" || line[0] == '#' {
			continue
		}
		urls = append(urls, line)
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading file: %w", err)
	}

	return urls, nil
}

// countSuccessful returns the number of successful scrapes (no error).
func countSuccessful(results []scraper.Result) int {
	count := 0
	for _, r := range results {
		if r.Error == "" {
			count++
		}
	}
	return count
}

// countErrors returns the number of failed scrapes.
func countErrors(results []scraper.Result) int {
	count := 0
	for _, r := range results {
		if r.Error != "" {
			count++
		}
	}
	return count
}
