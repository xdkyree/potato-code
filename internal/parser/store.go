package parser

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/scraper"
)

type ParsedDocument struct {
	ParsedAt  time.Time `json:"parsed_at"`
	Threads   []Thread  `json:"threads"`
	SavedPath string    `json:"-"`
}

func SaveParsed(outputDir string, rawDoc *scraper.RawDocument) (*ParsedDocument, error) {
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return nil, err
	}

	var threads []Thread
	for _, result := range rawDoc.Results {
		if result.Error == "" && result.Body != "" {
			thread, err := AutoExtract(result.Body, result.URL)
			if err != nil {
				continue
			}
			threads = append(threads, thread)
		}
	}

	doc := &ParsedDocument{
		ParsedAt: time.Now(),
		Threads:  threads,
	}

	filename := fmt.Sprintf("parsed_%s.json", time.Now().Format("20060102150405"))
	doc.SavedPath = filepath.Join(outputDir, filename)

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}

	if err := os.WriteFile(doc.SavedPath, data, 0644); err != nil {
		return nil, err
	}

	return doc, nil
}
