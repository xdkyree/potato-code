package rawstore

import "time"

// RawWebPage represents the raw HTML captured from a crawl, mapped to ClickHouse columns.
type RawWebPage struct {
	URL         string    `ch:"url"`
	ScrapedAt   time.Time `ch:"scraped_at"`
	StatusCode  uint16    `ch:"http_status"`
	Body        string    `ch:"html_body"`
	Markdown    string    `ch:"markdown_body"`
	ContentHash string    `ch:"content_hash"` // SimHash for content-based deduplication
}
