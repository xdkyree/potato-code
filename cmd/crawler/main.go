package main

import (
	"bufio"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/crawler"
	"github.com/kyree/darkweb-intel-pipeline/internal/extractor"
	"github.com/kyree/darkweb-intel-pipeline/internal/torhttp"
)

// Zone A: Target Crawler
//
// This service actively crawls .onion forums to discover new threads and sections.
// It starts from seed URLs (targets.txt or base URLs) and follows links to find more pages.
// This creates a feedback loop: crawl → scrape → parse → translate → extract → crawl more

func main() {
	log.Println("=== Target Crawler ===")

	targetsFile := "targets.txt"
	extractedDir := "data/extracted"
	rawDir := "data/raw"

	// Create Tor HTTP client
	torClient, err := torhttp.NewTorHTTPClient(torhttp.ClientConfig{
		SocksHost: "tor",
		SocksPort: 9050,
		UserAgent: "Mozilla/5.0 (Windows NT 10.0; rv:91.0) Gecko/20100101 Firefox/91.0",
		Timeout:   60 * time.Second,
	})
	if err != nil {
		log.Fatalf("Failed to create Tor client: %v", err)
	}

	// Configure crawler
	cfg := crawler.CrawlConfig{
		MaxDepth:       2,    // 0=seed, 1=links from seed, 2=links from those
		MaxPages:       50,   // Max pages to fetch per run
		SameDomainOnly: true, // Only follow links on same domain
	}

	// Create crawler service
	service := crawler.NewService(targetsFile, torClient, cfg)

	// Find latest extracted file
	latestExtracted, err := extractor.GetLatestFile(extractedDir, "extracted_")
	if err != nil {
		log.Printf("Warning: No extracted files found: %v", err)
		latestExtracted = ""
	}

	// Find latest raw file
	latestRaw := ""
	if entries, err := os.ReadDir(rawDir); err == nil {
		for i := len(entries) - 1; i >= 0; i-- {
			if !entries[i].IsDir() && filepath.Ext(entries[i].Name()) == ".json" {
				latestRaw = filepath.Join(rawDir, entries[i].Name())
				break
			}
		}
	}

	// Read seed URLs from targets.txt
	seeds := readTargets(targetsFile)
	if len(seeds) == 0 {
		log.Println("No seed URLs in targets.txt")
		return
	}

	log.Printf("Starting crawl from %d seed URLs", len(seeds))
	log.Printf("Config: max_depth=%d, max_pages=%d, same_domain_only=%v",
		cfg.MaxDepth, cfg.MaxPages, cfg.SameDomainOnly)

	// Actively crawl from seeds
	result, err := service.CrawlFromSeeds(seeds)
	if err != nil {
		log.Fatalf("Crawl failed: %v", err)
	}

	log.Printf("✓ Discovered %d new URLs", result.TotalFound)

	// Add discovered targets to targets.txt
	if result.TotalFound > 0 {
		newCount, err := service.AddToTargets(result.DiscoveredTargets)
		if err != nil {
			log.Fatalf("Failed to add targets: %v", err)
		}

		log.Printf("✓ Added %d new targets to %s", newCount, targetsFile)
		log.Printf("✓ Duplicates filtered: %d", result.TotalFound-newCount)
	}

	// Also check extracted/raw for passive discovery
	var passiveTargets []crawler.Target

	if latestExtracted != "" {
		log.Printf("Also checking extracted data: %s", filepath.Base(latestExtracted))
		r, err := service.DiscoverFromExtracted(latestExtracted)
		if err == nil && r.TotalFound > 0 {
			log.Printf("  Found %d URLs in extracted data", r.TotalFound)
			passiveTargets = append(passiveTargets, r.DiscoveredTargets...)
		}
	}

	if latestRaw != "" {
		log.Printf("Also checking raw data: %s", filepath.Base(latestRaw))
		r, err := service.DiscoverFromRaw(latestRaw)
		if err == nil && r.TotalFound > 0 {
			log.Printf("  Found %d URLs in raw data", r.TotalFound)
			passiveTargets = append(passiveTargets, r.DiscoveredTargets...)
		}
	}

	if len(passiveTargets) > 0 {
		extraCount, _ := service.AddToTargets(passiveTargets)
		if extraCount > 0 {
			log.Printf("✓ Added %d additional targets from passive discovery", extraCount)
		}
	}

	log.Println("✓ Crawl complete")
}

// readTargets reads URLs from targets.txt
func readTargets(path string) []string {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()

	var urls []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" && !strings.HasPrefix(line, "#") {
			urls = append(urls, line)
		}
	}
	return urls
}
