package crawler

// CrawlJob is the payload pushed to the crawl queue.
type CrawlJob struct {
	URL   string `json:"url"`
	Depth int    `json:"depth"`
}
