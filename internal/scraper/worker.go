package scraper

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"
)

// Worker is the core scraping worker function.
// Runs in a goroutine as part of a worker pool pattern.
//
// Design rationale:
// - Each worker is a long-lived goroutine that processes jobs from a shared channel.
// - Workers share a single HTTP client (Tor-enabled) to avoid recreating SOCKS5 connections.
// - Results are sent back via a results channel for centralized collection.
// - Context allows graceful shutdown of the worker pool.
func Worker(ctx context.Context, id int, client *http.Client, userAgent string, jobs <-chan Job, results chan<- Result) {
	log.Printf("[Worker %d] Started", id)

	for {
		select {
		case <-ctx.Done():
			log.Printf("[Worker %d] Shutting down", id)
			return
		case job, ok := <-jobs:
			if !ok {
				// Jobs channel closed, worker should exit
				log.Printf("[Worker %d] Jobs channel closed", id)
				return
			}

			log.Printf("[Worker %d] Scraping: %s", id, job.URL)
			result := scrapeURL(ctx, client, userAgent, job.URL)

			select {
			case results <- result:
				// Result sent successfully
			case <-ctx.Done():
				// Context cancelled while trying to send result
				return
			}
		}
	}
}

// scrapeURL performs the actual HTTP GET request and returns a Result.
// This is intentionally simple: just fetch and return raw HTML/text.
// No parsing, no JavaScript execution, no complex logic.
func scrapeURL(ctx context.Context, client *http.Client, userAgent, url string) Result {
	startTime := time.Now()

	// Create request with context for timeout/cancellation
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return Result{
			URL:       url,
			FetchedAt: startTime,
			Error:     fmt.Sprintf("failed to create request: %v", err),
		}
	}

	// Set User-Agent to blend in
	req.Header.Set("User-Agent", userAgent)

	// Execute request via Tor
	resp, err := client.Do(req)
	if err != nil {
		return Result{
			URL:       url,
			FetchedAt: startTime,
			Error:     fmt.Sprintf("request failed: %v", err),
		}
	}
	defer resp.Body.Close()

	// Read response body
	// TODO: Add size limit to prevent memory exhaustion on huge responses
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return Result{
			URL:        url,
			FetchedAt:  startTime,
			StatusCode: resp.StatusCode,
			Error:      fmt.Sprintf("failed to read response: %v", err),
		}
	}

	return Result{
		URL:        url,
		FetchedAt:  startTime,
		StatusCode: resp.StatusCode,
		Body:       string(body),
	}
}
