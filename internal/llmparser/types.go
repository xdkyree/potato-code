package llmparser

import "time"

// LLMExtracted represents structured data extracted by LLM from raw HTML
// Flexible schema supporting forums, marketplaces, wikis, blogs, and services
type LLMExtracted struct {
	URL          string            `ch:"url"`
	ExtractedAt  time.Time         `ch:"extracted_at"`
	ItemType     string            `ch:"item_type"`      // service/product/listing/forum_post/wiki_page
	Title        string            `ch:"title"`          // Generic title (was thread_title)
	Vendor       string            `ch:"vendor"`         // Seller/vendor/author/poster
	Contacts     []string          `ch:"contacts"`       // Real contact methods only
	Price        string            `ch:"price"`          // Actual price or empty
	Currency     string            `ch:"currency"`       // USD/BTC/EUR/etc or empty
	Description  string            `ch:"description"`    // Main content/summary
	ThreatLevel  string            `ch:"threat_level"`   // low/medium/high
	ServiceType  []string          `ch:"service_type"`   // ddos/carding/hacking/drugs/etc
	SourceChunk  string            `ch:"source_chunk"`   // Original text chunk for verification
	Confidence   string            `ch:"confidence"`     // high/medium/low - validation score
}

// ThreatFinding represents a single threat intelligence finding
// Used for batch processing where multiple findings can be extracted from one chunk
type ThreatFinding struct {
	ItemType     string   `json:"item_type"`      // service/product/listing/forum_post/wiki_page
	Title        string   `json:"title"`
	Vendor       string   `json:"vendor"`         // Username/seller/organization
	Contacts     []string `json:"contacts"`
	Price        string   `json:"price"`          // Empty if not applicable
	Currency     string   `json:"currency"`       // Empty if not applicable  
	Description  string   `json:"description"`
	ThreatLevel  string   `json:"threat_level"`
	ServiceType  []string `json:"service_type"`   // Replaces generic "tags"
	SourceChunk  string   `json:"source_chunk"`   // Internal field, populated by processor
}

// LLMResponse represents the batch response structure from Ollama
// Supports both single finding and multiple findings per chunk
type LLMResponse struct {
	Relevant bool            `json:"relevant"`  // Keep for backward compatibility
	Findings []ThreatFinding `json:"findings"`  // List-oriented structure
}

// ValidationResult contains validation checks for hallucination detection
type ValidationResult struct {
	IsValid          bool
	Confidence       string   // high/medium/low
	WarningFlags     []string // List of issues found
	SuspiciousFields []string // Fields that may be hallucinated
}
