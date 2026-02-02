package storage

import (
	"time"

	"github.com/google/uuid"
)

// ContentSegment represents a normalized markdown chunk stored before LLM processing
type ContentSegment struct {
	SegmentID           uuid.UUID  `ch:"segment_id"`
	SourceURL           string     `ch:"source_url"`
	SourcePageTitle     string     `ch:"source_page_title"`
	ContentChunk        string     `ch:"content_chunk"`
	ChunkSequenceIndex  uint8      `ch:"chunk_sequence_index"`
	TotalChunks         uint8      `ch:"total_chunks"`
	ChunkCreatedAt      time.Time  `ch:"chunk_created_at"`
	ExtractionStatus    SegmentStatus `ch:"extraction_status"` // 'Pending', 'Processed', 'Failed', 'Skipped'
	ProcessedAt         *time.Time `ch:"processed_at"`
	ErrorMessage        *string    `ch:"error_message"`
	ContentLength       int32      `ch:"content_length"`
	HasContacts         bool       `ch:"has_contacts"`
	HasPricing          bool       `ch:"has_pricing"`
	LanguageDetected    string     `ch:"language_detected"`
}

// ThreatIntel represents structured threat intelligence extracted by LLM
type ThreatIntel struct {
	IntelID             uuid.UUID       `ch:"intel_id"`
	SegmentID           uuid.UUID       `ch:"segment_id"`
	ThreatActor         string          `ch:"threat_actor"`
	ThreatGroup         string          `ch:"threat_group"`
	OfferType           OfferType       `ch:"offer_type"`
	ThreatCategory      string          `ch:"threat_category"`
	TargetLayer         TargetLayer     `ch:"target_layer"`
	PriceValue          float32         `ch:"price_value"`
	Currency            string          `ch:"currency"`
	ConfidenceScore     float32         `ch:"confidence_score"`
	ConfidenceLevel     ConfidenceLevel `ch:"confidence_level"` // 'low', 'medium', 'high'
	ThreatLevel         ThreatLevel     `ch:"threat_level"`     // 'low', 'medium', 'high', 'critical'
	EvidenceSnippet     string          `ch:"evidence_snippet"`
	FullContent         string          `ch:"full_content"`
	Contacts            []string        `ch:"contacts"`
	Tags                []string        `ch:"tags"`
	ValidationWarnings  []string        `ch:"validation_warnings"`
	ExtractedAt         time.Time       `ch:"extracted_at"`
}

// Type definitions
type SegmentStatus string
type OfferType string
type TargetLayer string
type ConfidenceLevel string
type ThreatLevel string

// SegmentStatus constants
const (
	StatusPending   SegmentStatus = "Pending"
	StatusProcessed SegmentStatus = "Processed"
	StatusFailed    SegmentStatus = "Failed"
	StatusSkipped   SegmentStatus = "Skipped"
)

// OfferType constants (19 types from schema)
const (
	OfferTypeDDoS              OfferType = "DDoS Service"
	OfferTypeBotnet            OfferType = "Botnet"
	OfferTypeRansomware        OfferType = "Ransomware"
	OfferTypeMalware           OfferType = "Malware"
	OfferTypeExploit           OfferType = "Exploit/Zero-Day"
	OfferTypeDatabase          OfferType = "Database"
	OfferTypeCredentials       OfferType = "Credentials"
	OfferTypePhishing          OfferType = "Phishing Kit"
	OfferTypeCryptojacking     OfferType = "Cryptojacking"
	OfferTypeLoader            OfferType = "Loader/Crypter"
	OfferTypeAccessBroker      OfferType = "Access Broker"
	OfferTypeCarding           OfferType = "Carding"
	OfferTypeDropService       OfferType = "Drop Service"
	OfferTypeDataBreach        OfferType = "Data Breach"
	OfferTypeAPT               OfferType = "APT Tools"
	OfferTypeInsider           OfferType = "Insider Threat"
	OfferTypeCryptocurrency    OfferType = "Cryptocurrency"
	OfferTypeVPN               OfferType = "VPN/Proxy"
	OfferTypeTutorial          OfferType = "Tutorial"
	OfferTypeOther             OfferType = "Other"
)

// TargetLayer constants
const (
	TargetLayerL4      TargetLayer = "L4"
	TargetLayerL7      TargetLayer = "L7"
	TargetLayerMixed   TargetLayer = "Mixed"
)

// ConfidenceLevel constants
const (
	ConfidenceLevelLow    ConfidenceLevel = "low"
	ConfidenceLevelMedium ConfidenceLevel = "medium"
	ConfidenceLevelHigh   ConfidenceLevel = "high"
)

// ThreatLevel constants
const (
	ThreatLevelLow      ThreatLevel = "low"
	ThreatLevelMedium   ThreatLevel = "medium"
	ThreatLevelHigh     ThreatLevel = "high"
	ThreatLevelCritical ThreatLevel = "critical"
)
