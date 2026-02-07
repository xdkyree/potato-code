package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"

	"github.com/kyree/darkweb-intel-pipeline/internal/extractor"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	log.Println("=== Advanced Threat Intelligence Extractor Test ===")

	// Sample dark web content with DDoS/Botnet indicators
	sampleHTML := `<html>
<head><title>Professional DDoS Service - Layer 7 Attacks</title></head>
<body>
	<h1>PREMIUM DDOS SERVICE - BYPASS CLOUDFLARE</h1>
	
	<div class="post">
		<p><strong>Author:</strong> CyberWarrior_2024</p>
		<p>
			We offer professional DDoS attacks with custom Mirai botnet (15,000+ zombies).
			Specializing in Layer 7 HTTP floods and UDP amplification.
		</p>
		
		<h2>Pricing</h2>
		<ul>
			<li>24 Hours - $50 USD</li>
			<li>7 Days - $200 USD</li>
			<li>30 Days - $600 USD</li>
		</ul>
		
		<h2>Capabilities</h2>
		<ul>
			<li>Bypass Cloudflare, DDos-Guard protection</li>
			<li>Target ports: 80, 443, 53</li>
			<li>Methods: HTTP-GET, SYN Flood, DNS Amplification</li>
			<li>Up to 500 Gbps attacks</li>
		</ul>
		
		<h2>Contact</h2>
		<p>Telegram: @ddos_master_pro</p>
		<p>Email: cyberwar@securemail.onion</p>
		<p>Onion: 7fa6xlti5joarlmkuhjaifa47ukgcwz6tfndgax45ocyn4rixm632jid.onion</p>
		<p>BTC: 1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa</p>
		<p>XMR: 42ey1afDFnn4886T7196doS9GPMzexD9gXpsZJDwVjeRVdFCSoHnv7KPbBeGpzJBzHRCAs9UxqeoyFQMYbqSWYTfJJQAWDm</p>
		
		<h2>Recent Hits</h2>
		<p>Successfully attacked gaming-server.com (3-hour downtime)</p>
		<p>Target IP: 185.220.101.50:25565 - Minecraft server offline</p>
	</div>
</body>
</html>`

	// Test 1: Hard Indicator Extraction
	log.Println("\n=== TEST 1: Hard Indicator Extraction ===")
	testHardExtraction(sampleHTML)

	// Test 2: Quick Analysis
	log.Println("\n=== TEST 2: Quick Analysis ===")
	testQuickAnalysis(sampleHTML)

	// Test 3: LLM Extraction (if available)
	log.Println("\n=== TEST 3: LLM-Based Threat Intelligence ===")
	testLLMExtraction(sampleHTML)

	// Test 4: Full Advanced Extraction
	log.Println("\n=== TEST 4: Complete Advanced Extraction ===")
	testAdvancedExtraction(sampleHTML)

	log.Println("\n✓ All tests completed!")
}

func testHardExtraction(html string) {
	text, _ := extractor.HTMLToMarkdown(html)
	hardIOCs := extractor.ExtractHardIndicators(text)

	log.Printf("Found %d total indicators:", hardIOCs.Count())
	log.Printf("  - Crypto Wallets: %d", len(hardIOCs.CryptoWallets))
	for _, wallet := range hardIOCs.CryptoWallets {
		log.Printf("    [%s] %s", wallet.Type, wallet.Address)
	}

	log.Printf("  - Emails: %d", len(hardIOCs.Emails))
	for _, email := range hardIOCs.Emails {
		log.Printf("    %s", email)
	}

	log.Printf("  - Telegram: %d", len(hardIOCs.Telegram))
	for _, tg := range hardIOCs.Telegram {
		log.Printf("    %s", tg)
	}

	log.Printf("  - Onion Links: %d", len(hardIOCs.OnionLinks))
	for _, onion := range hardIOCs.OnionLinks {
		log.Printf("    %s", onion)
	}

	log.Printf("  - IP Addresses: %d", len(hardIOCs.IPAddresses))
	for _, ip := range hardIOCs.IPAddresses {
		log.Printf("    %s", ip)
	}
}

func testQuickAnalysis(html string) {
	cfg := extractor.LoadLLMConfigFromEnv()
	provider, _ := extractor.NewLLMProvider(cfg)
	advExtractor := extractor.NewAdvancedExtractor(provider)

	text, _ := extractor.HTMLToMarkdown(html)
	analysis := advExtractor.PerformQuickAnalysis(text)

	log.Printf("Quick Analysis Results:")
	log.Printf("  Has Hard IOCs: %v", analysis.HasHardIOCs)
	log.Printf("  IOC Count: %d", analysis.IOCCount)
	log.Printf("  Threat Category: %s", analysis.ThreatCategory)
	log.Printf("  Threat Level: %s", analysis.ThreatLevel)
	log.Printf("  Should Investigate: %v", analysis.ShouldInvestigate)
}

func testLLMExtraction(html string) {
	cfg := extractor.LoadLLMConfigFromEnv()

	provider, err := extractor.NewLLMProvider(cfg)
	if err != nil {
		log.Printf("⚠️  LLM provider not available: %v", err)
		log.Printf("   Set LLM_BACKEND and appropriate API keys to test LLM extraction")
		return
	}

	log.Printf("Using LLM provider: %s", provider.Name())

	markdown, _ := extractor.HTMLToMarkdown(html)
	ctx := context.Background()
	intel, err := provider.Analyze(ctx, markdown)
	if err != nil {
		log.Printf("❌ LLM analysis failed: %v", err)
		return
	}

	log.Printf("✓ Threat Intelligence Extracted:")
	log.Printf("  Category: %s", intel.Category)
	log.Printf("  Actor: %s", intel.Actor)
	log.Printf("  Intent: %s", intel.Intent)
	log.Printf("  Price: %s", intel.Price)
	log.Printf("  Target: %s", intel.Target)
	log.Printf("  Botnet: %s", intel.BotnetName)
	log.Printf("  Method: %s", intel.Method)
	log.Printf("  Port: %s", intel.Port)
	log.Printf("  Confidence: %d/10", intel.Confidence)
}

func testAdvancedExtraction(html string) {
	cfg := extractor.LoadLLMConfigFromEnv()
	provider, _ := extractor.NewLLMProvider(cfg)
	advExtractor := extractor.NewAdvancedExtractor(provider)

	ctx := context.Background()
	result, err := advExtractor.ExtractFromHTML(ctx, html, "test://sample-ddos-service.onion")
	if err != nil {
		log.Printf("❌ Extraction failed: %v", err)
		return
	}

	// Pretty print JSON
	jsonData, _ := json.MarshalIndent(result, "", "  ")

	// Save to file
	outputFile := "test/advanced_extraction_output.json"
	os.MkdirAll("test", 0755)
	if err := os.WriteFile(outputFile, jsonData, 0644); err != nil {
		log.Printf("❌ Failed to write output: %v", err)
	} else {
		log.Printf("✓ Full extraction saved to: %s", outputFile)
	}

	// Print summary
	log.Printf("\nExtraction Summary:")
	log.Printf("  Source: %s", result.SourceFile)
	log.Printf("  Threads: %d", len(result.Threads))
	if result.HardIOCs != nil {
		log.Printf("  Hard IOCs: %d", result.HardIOCs.Count())
	}
	if result.ThreatIntel != nil {
		log.Printf("  Threat Category: %s", result.ThreatIntel.Category)
		if len(result.Threads) > 0 {
			log.Printf("  Threat Level: %s", result.Threads[0].ThreatLevel)
		}
	}
}

// Example of batch extraction
func exampleBatchExtraction() {
	cfg := extractor.LoadLLMConfigFromEnv()
	provider, _ := extractor.NewLLMProvider(cfg)
	advExtractor := extractor.NewAdvancedExtractor(provider)

	htmlDocs := map[string]string{
		"http://forum1.onion/thread1": "<html>DDoS service content...</html>",
		"http://forum2.onion/thread2": "<html>Botnet for sale...</html>",
		"http://market.onion/listing": "<html>Hacking tools...</html>",
	}

	ctx := context.Background()
	results, err := advExtractor.BatchExtractFromHTML(ctx, htmlDocs)
	if err != nil {
		log.Printf("Batch extraction error: %v", err)
		return
	}

	fmt.Printf("Processed %d documents\n", len(results))
	for _, result := range results {
		fmt.Printf("  - %s: %d IOCs found\n", result.SourceFile, result.HardIOCs.Count())
	}
}
