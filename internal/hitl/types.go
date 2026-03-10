package hitl

import "time"

var AllowedLabels = map[string]struct{}{
	"Botnet":     {},
	"DDoS":       {},
	"Market":     {},
	"Leak":       {},
	"Ransomware": {},
	"Malware":    {},
	"Other":      {},
}

type ReviewKey struct {
	URL         string    `json:"url"`
	ExtractedAt time.Time `json:"extracted_at"`
	ChunkIndex  uint16    `json:"chunk_index"`
}

type ReviewListItem struct {
	URL              string    `json:"url" ch:"url"`
	ExtractedAt      time.Time `json:"extracted_at" ch:"extracted_at"`
	ChunkIndex       uint16    `json:"chunk_index" ch:"chunk_index"`
	ItemType         string    `json:"item_type" ch:"item_type"`
	Title            string    `json:"title" ch:"title"`
	Vendor           string    `json:"vendor" ch:"vendor"`
	Price            string    `json:"price" ch:"price"`
	Description      string    `json:"description" ch:"description"`
	Confidence       uint8     `json:"confidence" ch:"confidence"`
	ScreenshotAt     time.Time `json:"screenshot_at" ch:"screenshot_at"`
	ScreenshotBytes  uint64    `json:"screenshot_bytes" ch:"screenshot_bytes"`
	ReviewedAt       time.Time `json:"reviewed_at" ch:"reviewed_at"`
	AnalystID        string    `json:"analyst_id" ch:"analyst_id"`
	Label            string    `json:"label" ch:"label"`
	VerifiedTitle    string    `json:"verified_title" ch:"verified_title"`
	VerifiedItemType string    `json:"verified_item_type" ch:"verified_item_type"`
	VerifiedVendor   string    `json:"verified_vendor" ch:"verified_vendor"`
	VerifiedPrice    string    `json:"verified_price" ch:"verified_price"`
	VerifiedDesc     string    `json:"verified_description" ch:"verified_description"`
	Note             string    `json:"note" ch:"note"`
}

type ReviewUpsertRequest struct {
	URL              string    `json:"url"`
	ExtractedAt      time.Time `json:"extracted_at"`
	ChunkIndex       uint16    `json:"chunk_index"`
	AnalystID        string    `json:"analyst_id"`
	Label            string    `json:"label"`
	VerifiedTitle    string    `json:"verified_title"`
	VerifiedItemType string    `json:"verified_item_type"`
	VerifiedVendor   string    `json:"verified_vendor"`
	VerifiedPrice    string    `json:"verified_price"`
	VerifiedDesc     string    `json:"verified_description"`
	Note             string    `json:"note"`
}

type ReviewRecord struct {
	URL              string    `ch:"url"`
	ExtractedAt      time.Time `ch:"extracted_at"`
	ChunkIndex       uint16    `ch:"chunk_index"`
	ReviewedAt       time.Time `ch:"reviewed_at"`
	AnalystID        string    `ch:"analyst_id"`
	Label            string    `ch:"label"`
	VerifiedTitle    string    `ch:"verified_title"`
	VerifiedItemType string    `ch:"verified_item_type"`
	VerifiedVendor   string    `ch:"verified_vendor"`
	VerifiedPrice    string    `ch:"verified_price"`
	VerifiedDesc     string    `ch:"verified_description"`
	Note             string    `ch:"note"`
}

type ListOptions struct {
	ItemTypes []string
	Status    string
	Search    string
	Limit     int
	Offset    int
}
