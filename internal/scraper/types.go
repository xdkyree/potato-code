package scraper

import (
	"time"
)

// Job represents a single URL to scrape.
// Passed to worker goroutines via a channel.
type Job struct {
	URL string
}

// Result represents the outcome of scraping a single URL.
// Returned by worker goroutines via a results channel.
type Result struct {
	URL        string    `json:"url"`
	FetchedAt  time.Time `json:"fetched_at"`
	StatusCode int       `json:"status_code"`
	Body       string    `json:"body"`
	Error      string    `json:"error,omitempty"`
}

// RawDocument is the top-level structure for a collection of scrape results.
// Saved to disk as raw_<timestamp>.json.
type RawDocument struct {
	ScrapedAt time.Time `json:"scraped_at"`
	Results   []Result  `json:"results"`
}
