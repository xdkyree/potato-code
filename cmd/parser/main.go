package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/parser"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
)

func main() {
	log.Println("=== HTML Parser (Zone A.5) ===")

	inputFile := flag.String("input", "", "Path to raw JSON file from scraper (optional - defaults to latest)")
	inputDir := flag.String("inputdir", "data/raw", "Directory containing raw JSON files")
	outputDir := flag.String("output", "data/parsed", "Output directory for parsed threads")
	flag.Parse()

	// If no input file specified, find the latest raw file
	if *inputFile == "" {
		latest, err := findLatestRawFile(*inputDir)
		if err != nil {
			log.Fatalf("Failed to find raw file: %v", err)
		}
		*inputFile = latest
	}

	log.Printf("Input: %s", *inputFile)
	log.Printf("Output: %s", *outputDir)

	rawDoc, err := rawstore.LoadByPath(*inputFile)
	if err != nil {
		log.Fatalf("Failed to load raw document: %v", err)
	}

	log.Printf("Loaded %d results", len(rawDoc.Results))

	doc, err := parser.SaveParsed(*outputDir, rawDoc)
	if err != nil {
		log.Fatalf("Failed to save parsed data: %v", err)
	}

	totalPosts := 0
	for _, thread := range doc.Threads {
		totalPosts += len(thread.Posts)
	}

	log.Printf("✓ Parsed %d threads with %d posts total", len(doc.Threads), totalPosts)
	log.Printf("✓ Saved to: %s", doc.SavedPath)
}

// findLatestRawFile returns the most recently modified raw_*.json file
func findLatestRawFile(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}

	var latestFile string
	var latestTime time.Time

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		name := entry.Name()
		if !strings.HasPrefix(name, "raw_") || !strings.HasSuffix(name, ".json") {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			continue
		}

		if info.ModTime().After(latestTime) {
			latestTime = info.ModTime()
			latestFile = filepath.Join(dir, name)
		}
	}

	if latestFile == "" {
		return "", os.ErrNotExist
	}

	return latestFile, nil
}
