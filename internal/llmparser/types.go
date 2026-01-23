package llmparser

import "time"

// LLMExtracted represents structured data extracted by LLM from raw HTML
type LLMExtracted struct {
	URL         string            `ch:"url"`
	ExtractedAt time.Time         `ch:"extracted_at"`
	ThreadTitle string            `ch:"thread_title"`
	Author      string            `ch:"author"`
	Contacts    []string          `ch:"contacts"`      // JSON array stored as String in ClickHouse
	Pricing     string            `ch:"pricing"`       // Free-form text or structured
	Content     string            `ch:"content"`       // Main text content
	ThreatLevel string            `ch:"threat_level"`  // low/medium/high
	Tags        []string          `ch:"tags"`          // Categorization tags
}
