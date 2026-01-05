package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/translator"
)

// Zone B: Translator (Low Risk, No Network)
//
// This service translates parsed content from one language to another.
// Design rationale:
// - Runs with no network access except to translation API
// - Reads parsed JSON files and outputs translated JSON files
// - Supports multiple translation backends (Google, LibreTranslate)
// - Batches translation requests for efficiency
// - Can run on the latest parsed file or a specific file

func main() {
	log.Println("=== Translation Service ===")

	// Load configuration
	cfg := config.Load()
	log.Printf("Config: LibreTranslate at %s, TargetLang=%s",
		cfg.Translator.APIURL, cfg.Translator.TargetLang)
	log.Printf("Input: %s, Output: %s", cfg.Translator.InputDir, cfg.Translator.OutputDir)

	// Ensure output directory exists
	if err := os.MkdirAll(cfg.Translator.OutputDir, 0755); err != nil {
		log.Fatalf("Failed to create output directory: %v", err)
	}

	// Create LibreTranslate client
	client := translator.NewClient(cfg.Translator.APIURL)

	// Create translation service
	service := translator.NewService(client, "auto", cfg.Translator.TargetLang, cfg.Translator.BatchSize)

	// Determine which file to translate
	var inputFile string
	if len(os.Args) > 1 {
		// File specified as argument
		inputFile = os.Args[1]
		if !filepath.IsAbs(inputFile) {
			inputFile = filepath.Join(cfg.Translator.InputDir, inputFile)
		}
	} else {
		// Find latest parsed file
		latest, err := translator.GetLatestFile(cfg.Translator.InputDir, "parsed_")
		if err != nil {
			log.Fatalf("Failed to find parsed file: %v", err)
		}
		inputFile = latest
	}

	log.Printf("Input file: %s", inputFile)

	// Check if file exists
	if _, err := os.Stat(inputFile); os.IsNotExist(err) {
		log.Fatalf("Input file does not exist: %s", inputFile)
	}

	// Translate the file
	startTime := time.Now()
	translated, err := service.TranslateFile(inputFile)
	if err != nil {
		log.Fatalf("Translation failed: %v", err)
	}
	duration := time.Since(startTime)

	// Generate output filename
	timestamp := time.Now().Format("20060102150405")
	outputFile := filepath.Join(cfg.Translator.OutputDir, fmt.Sprintf("translated_%s.json", timestamp))

	// Save translated data
	if err := service.SaveTranslatedData(translated, outputFile); err != nil {
		log.Fatalf("Failed to save translated data: %v", err)
	}

	// Count total posts translated
	totalPosts := 0
	for _, thread := range translated.Threads {
		totalPosts += len(thread.Posts)
	}

	log.Printf("✓ Translation complete in %s", duration.Round(time.Millisecond))
	log.Printf("✓ Translated %d threads, %d posts", len(translated.Threads), totalPosts)
	log.Printf("✓ Output saved to: %s", outputFile)
}
