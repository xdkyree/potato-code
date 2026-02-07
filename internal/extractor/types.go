package extractor

import "time"

// ExtractedData represents extracted intelligence from translated posts
type ExtractedData struct {
	ExtractedAt time.Time     `json:"extracted_at"`
	SourceFile  string        `json:"source_file"`
	Threads     []ThreadIntel `json:"threads"`
	HardIOCs    *HardIOCs     `json:"hard_iocs,omitempty"`    // Hard indicators extracted via regex
	ThreatIntel *ThreatIntel  `json:"threat_intel,omitempty"` // Soft intel extracted via LLM
}

// ThreadIntel represents intelligence extracted from a single thread
type ThreadIntel struct {
	ThreadTitle     string           `json:"thread_title"`
	ThreadURL       string           `json:"thread_url,omitempty"`
	ServiceProvider *ServiceProvider `json:"service_provider,omitempty"` // Primary service advertiser
	SupportingPosts []SupportingPost `json:"supporting_posts,omitempty"` // Reviews, questions, etc.
	ThreatLevel     string           `json:"threat_level,omitempty"`     // "high", "medium", "low"
	Classification  []string         `json:"classification,omitempty"`   // "ddos-service", "hacking", "carding"
	HardIOCs        *HardIOCs        `json:"hard_iocs,omitempty"`        // Hard indicators for this thread
	ThreatIntel     *ThreatIntel     `json:"threat_intel,omitempty"`     // Threat intel for this thread
}

// ServiceProvider represents the main service advertiser in a thread
type ServiceProvider struct {
	Author     string      `json:"author"`
	PostID     string      `json:"post_id"`
	Contacts   []Contact   `json:"contacts,omitempty"`
	Pricing    []PriceInfo `json:"pricing,omitempty"`
	Services   []string    `json:"services,omitempty"`  // What they offer
	Targets    []string    `json:"targets,omitempty"`   // What they target
	PostCount  int         `json:"post_count"`          // How many posts in thread
	Confidence string      `json:"confidence"`          // "high", "medium", "low"
	HardIOCs   *HardIOCs   `json:"hard_iocs,omitempty"` // Hard indicators from this provider
}

// SupportingPost represents additional context (reviews, questions, etc.)
type SupportingPost struct {
	Author    string    `json:"author"`
	PostID    string    `json:"post_id"`
	Type      string    `json:"type"`      // "review", "question", "warning", "endorsement"
	Sentiment string    `json:"sentiment"` // "positive", "negative", "neutral"
	Contacts  []Contact `json:"contacts,omitempty"`
}

// Contact represents extracted contact information
type Contact struct {
	Type  string `json:"type"`  // "telegram", "email", "url", "onion"
	Value string `json:"value"` // The actual contact
}

// PriceInfo represents pricing information
type PriceInfo struct {
	Duration string `json:"duration"` // "24 hours", "7 days", etc.
	Price    string `json:"price"`    // "$150", "700$", etc.
	Currency string `json:"currency"` // "USD", "BTC", etc.
}
