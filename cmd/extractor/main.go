package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/extractor"
)

// Zone B: Intelligence Extractor (Low Risk, No Network)
//
// This service extracts identifiable information from translated posts:
// - Contact information (Telegram, email, URLs)
// - Pricing and payment details
// - Service capabilities and targets
// - Keywords for threat classification

func main() {
	log.Println("=== Intelligence Extractor ===")

	inputDir := "data/translated"
	outputDir := "data/extracted"

	log.Printf("Input: %s, Output: %s", inputDir, outputDir)

	// Ensure output directory exists
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		log.Fatalf("Failed to create output directory: %v", err)
	}

	// Create extraction service
	service := extractor.NewService()

	// Determine which file to extract from
	var inputFile string
	if len(os.Args) > 1 {
		// File specified as argument
		inputFile = os.Args[1]
		if !filepath.IsAbs(inputFile) {
			inputFile = filepath.Join(inputDir, inputFile)
		}
	} else {
		// Find latest translated file
		latest, err := extractor.GetLatestFile(inputDir, "translated_")
		if err != nil {
			log.Fatalf("Failed to find translated file: %v", err)
		}
		inputFile = latest
	}

	log.Printf("Input file: %s", inputFile)

	// Check if file exists
	if _, err := os.Stat(inputFile); os.IsNotExist(err) {
		log.Fatalf("Input file does not exist: %s", inputFile)
	}

	// Extract intelligence
	startTime := time.Now()
	extracted, err := service.ExtractFromFile(inputFile)
	if err != nil {
		log.Fatalf("Extraction failed: %v", err)
	}
	duration := time.Since(startTime)

	// Generate output filename
	timestamp := time.Now().Format("20060102150405")
	outputFile := filepath.Join(outputDir, fmt.Sprintf("extracted_%s.json", timestamp))

	// Save extracted data
	if err := service.SaveExtractedData(extracted, outputFile); err != nil {
		log.Fatalf("Failed to save extracted data: %v", err)
	}

	// Statistics
	totalProviders := 0
	totalContacts := 0
	totalPricing := 0
	highThreat := 0
	
	for _, thread := range extracted.Threads {
		if thread.ServiceProvider != nil {
			totalProviders++
			totalContacts += len(thread.ServiceProvider.Contacts)
			totalPricing += len(thread.ServiceProvider.Pricing)
		}
		if thread.ThreatLevel == "high" {
			highThreat++
		}
	}

	log.Printf("✓ Extraction complete in %s", duration.Round(time.Millisecond))
	log.Printf("✓ Analyzed %d threads, identified %d service providers", len(extracted.Threads), totalProviders)
	log.Printf("✓ Extracted %d contacts, %d pricing entries", totalContacts, totalPricing)
	log.Printf("✓ High threat threads: %d", highThreat)
	log.Printf("✓ Output saved to: %s", outputFile)
}
