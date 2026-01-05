package crawler

// Target represents a URL to be scraped
type Target struct {
	URL    string `json:"url"`
	Source string `json:"source"` // Where we found it
	Type   string `json:"type"`   // "forum", "marketplace", "service"
	Depth  int    `json:"depth"`  // How many hops from seed
}

// CrawlResult represents discovered targets
type CrawlResult struct {
	DiscoveredTargets []Target `json:"discovered_targets"`
	TotalFound        int      `json:"total_found"`
	NewTargets        int      `json:"new_targets"`
}

// CrawlConfig controls crawler behavior
type CrawlConfig struct {
	MaxDepth       int
	MaxPages       int
	SameDomainOnly bool
}
