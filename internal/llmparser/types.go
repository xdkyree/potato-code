package llmparser

import "time"

// LLMExtracted represents structured data extracted by LLM from raw HTML
type LLMExtracted struct {
	URL         string    `ch:"url"`
	ExtractedAt time.Time `ch:"extracted_at"`
	ItemType    string    `ch:"item_type"`    // DDoS/Ransomware/Leak/Market/Botnet/etc
	Title       string    `ch:"title"`        // Descriptive title
	Vendor      string    `ch:"vendor"`       // Seller/actor/username
	Contacts    []string  `ch:"contacts"`     // Contact methods
	Price       string    `ch:"price"`        // Price if mentioned
	Currency    string    `ch:"currency"`     // Currency if mentioned
	Description string    `ch:"description"`  // Main content summary
	ThreatLevel string    `ch:"threat_level"` // low/medium/high
	ServiceType []string  `ch:"service_type"` // Categories
	SourceChunk string    `ch:"source_chunk"` // Original text for verification
	Confidence  uint8     `ch:"confidence"`   // Confidence score (1-100)

	// Smart chunking metadata
	ChunkIndex        uint16 `ch:"chunk_index"`         // Which chunk this came from (0-based)
	TotalChunks       uint16 `ch:"total_chunks"`        // How many chunks the page was split into
	ChunkMethod       string `ch:"chunk_method"`        // 'smart', 'fallback', or 'single'
	IOCLocationsCount uint16 `ch:"ioc_locations_count"` // How many IOC/keyword locations were found
}
