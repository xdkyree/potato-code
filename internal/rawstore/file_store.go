package rawstore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/scraper"
)

// FileStore provides simple file-based storage for raw scrape results.
// This is a temporary solution; in production, replace with a message queue or database.
type FileStore struct {
	baseDir string
}

// NewFileStore creates a new FileStore instance.
func NewFileStore(baseDir string) (*FileStore, error) {
	// Ensure base directory exists
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create base directory: %w", err)
	}

	return &FileStore{
		baseDir: baseDir,
	}, nil
}

// Save writes a RawDocument to disk as JSON.
// Filename format: raw_<timestamp>.json
func (fs *FileStore) Save(doc scraper.RawDocument) (string, error) {
	// Generate filename with timestamp
	timestamp := doc.ScrapedAt.Format("20060102150405")
	filename := fmt.Sprintf("raw_%s.json", timestamp)
	filepath := filepath.Join(fs.baseDir, filename)

	// Marshal to JSON with indentation for readability
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to marshal document: %w", err)
	}

	// Write to file
	if err := os.WriteFile(filepath, data, 0644); err != nil {
		return "", fmt.Errorf("failed to write file: %w", err)
	}

	return filepath, nil
}

// Load reads a RawDocument from disk.
func (fs *FileStore) Load(filename string) (*scraper.RawDocument, error) {
	filepath := filepath.Join(fs.baseDir, filename)

	data, err := os.ReadFile(filepath)
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	var doc scraper.RawDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("failed to unmarshal document: %w", err)
	}

	return &doc, nil
}

// LoadByPath reads a RawDocument from an absolute path.
func LoadByPath(path string) (*scraper.RawDocument, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	var doc scraper.RawDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("failed to unmarshal document: %w", err)
	}

	return &doc, nil
}

// SaveSTIX writes STIX bundle JSON to disk.
// Filename format: stix_<timestamp>.json
func SaveSTIX(baseDir string, bundleJSON []byte) (string, error) {
	// Ensure base directory exists
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create base directory: %w", err)
	}

	// Generate filename with timestamp
	timestamp := time.Now().Format("20060102150405")
	filename := fmt.Sprintf("stix_%s.json", timestamp)
	filepath := filepath.Join(baseDir, filename)

	// Write to file
	if err := os.WriteFile(filepath, bundleJSON, 0644); err != nil {
		return "", fmt.Errorf("failed to write file: %w", err)
	}

	return filepath, nil
}
