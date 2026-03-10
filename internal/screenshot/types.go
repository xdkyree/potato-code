package screenshot

import "time"

// Job is the queue payload for screenshot capture.
type Job struct {
	URL               string    `json:"url"`
	SourceExtractedAt time.Time `json:"source_extracted_at,omitempty"`
}

// Record is one screenshot row stored in ClickHouse.
type Record struct {
	URL               string    `ch:"url"`
	CapturedAt        time.Time `ch:"captured_at"`
	Format            string    `ch:"format"`
	Width             uint32    `ch:"width"`
	Height            uint32    `ch:"height"`
	FileSizeBytes     uint64    `ch:"file_size_bytes"`
	ImageBlob         string    `ch:"image_blob"`
	CaptureError      string    `ch:"capture_error"`
	SourceExtractedAt time.Time `ch:"source_extracted_at"`
}

// Result contains screenshot bytes and metadata from a capture operation.
type Result struct {
	Bytes  []byte
	Format string
	Width  uint32
	Height uint32
}
