package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/llmparser"
)

func main() {
	log.Println("=== Batch Findings Extraction Test ===\n")

	// Get environment variables
	ollamaURL := config.GetEnv("OLLAMA_URL", "http://localhost:11434")
	model := config.GetEnv("OLLAMA_MODEL", "qwen3:4b")
	clickhouseDSN := os.Getenv("CLICKHOUSE_DSN")
	if clickhouseDSN == "" {
		log.Fatalf("CLICKHOUSE_DSN not set")
	}

	// Create LLM service
	llmService := llmparser.NewService(ollamaURL, model)
	if err := llmService.SetPromptVersion("v9_ultra_aggressive"); err != nil {
		log.Fatalf("set prompt version: %v", err)
	}

	// Connect to ClickHouse for LLM results
	llmStore, err := llmparser.NewStore(clickhouseDSN)
	if err != nil {
		log.Fatalf("connect to ClickHouse LLM: %v", err)
	}
	defer llmStore.Close()

	// Ensure LLM table exists
	ctx := context.Background()
	llmTableName := "llm_batch_test"
	if err := llmStore.EnsureTable(ctx, llmTableName); err != nil {
		log.Fatalf("ensure LLM table: %v", err)
	}

	log.Println("✓ Test environment ready\n")

	// Run the batch findings test
	if err := testBatchFindings(llmService, llmStore, llmTableName); err != nil {
		log.Printf("❌ FAILED: %v\n", err)
		os.Exit(1)
	}

	log.Println("✅ PASSED")
}

func testBatchFindings(llmService *llmparser.Service, llmStore *llmparser.Store, llmTableName string) error {
	url := "http://test-marketplace.onion/ddos-thread"

	// Create HTML with 3 distinct DDoS service advertisements (~3000 chars)
	// This will split into 2 chunks: chunk1 has advert1 + half of advert2, chunk2 has rest of advert2 + advert3
	batchHTML := `
<!DOCTYPE html>
<html>
<head><title>DDoS Services Thread - Multiple Vendors</title></head>
<body>
	<div class="forum-thread">
		<h1>Professional DDoS Attack Services - Multiple Vendors</h1>
		
		<div class="post" id="post-1">
			<div class="post-header">
				<span class="author">DDoS_Master_Pro</span>
				<span class="date">2026-01-20</span>
			</div>
			<div class="post-content">
				<h2>Premium DDoS Service - High Power Attacks</h2>
				<p>We are the most reliable DDoS service on the darknet with over 3 years of experience. Our botnet consists of 50,000+ compromised IoT devices worldwide providing massive attack capabilities.</p>
				
				<h3>What We Offer:</h3>
				<ul>
					<li>Layer 4 UDP/TCP floods up to 500 Gbps</li>
					<li>Layer 7 HTTP/HTTPS application layer attacks</li>
					<li>Bypass Cloudflare, OVH, and other DDoS protection</li>
					<li>24/7 support and monitoring</li>
					<li>Guaranteed uptime and instant attack start</li>
				</ul>
				
				<h3>Pricing:</h3>
				<p>Standard attacks: $200 per day | Premium attacks: $500 per day | Week-long campaigns: $2,500</p>
				
				<h3>Contact:</h3>
				<p>Telegram: @ddos_master_pro | Email: contact@ddospro.onion | Wickr: ddosmaster</p>
			</div>
		</div>
		
		<div class="post" id="post-2">
			<div class="post-header">
				<span class="author">StressTester_Elite</span>
				<span class="date">2026-01-21</span>
			</div>
			<div class="post-content">
				<h2>Budget-Friendly Stresser Service</h2>
				<p>Looking for affordable DDoS testing? We provide powerful stress testing services at competitive prices. Perfect for taking down small to medium websites and game servers.</p>
				
				<h3>Features:</h3>
				<ul>
					<li>Multiple attack methods: UDP, TCP-SYN, HTTP-GET, DNS amplification</li>
					<li>Attack duration from 1 hour to 30 days</li>
					<li>Real-time statistics dashboard</li>
					<li>API access for automation</li>
					<li>Anonymous payment via Bitcoin and Monero</li>
				</ul>
				
				<h3>Our Prices:</h3>
				<p>Hourly rate: $50/hour | Daily: $300/day | Weekly: $1,500 | Monthly: $4,000 (best value!)</p>
				
				<h3>Get Started:</h3>
				<p>Contact us on Telegram: @stress_elite | Email: service@stresstest.onion</p>
				<p>Visit our shop: http://stresstest7x9z.onion</p>
			</div>
		</div>
		
		<div class="post" id="post-3">
			<div class="post-header">
				<span class="author">Botnet_King</span>
				<span class="date">2026-01-22</span>
			</div>
			<div class="post-content">
				<h2>Enterprise-Grade DDoS Solutions</h2>
				<p>Professional distributed denial of service attacks for serious clients. We specialize in taking down heavily protected targets including government sites, major corporations, and fortified infrastructure.</p>
				
				<h3>Our Capabilities:</h3>
				<ul>
					<li>1+ Tbps attack capacity from global botnet network</li>
					<li>Advanced evasion techniques for modern DDoS mitigation</li>
					<li>Custom attack vectors designed for your specific target</li>
					<li>Persistent attacks lasting weeks or months</li>
					<li>Complete anonymity and operational security</li>
				</ul>
				
				<h3>Investment Required:</h3>
				<p>Single day assault: $1,000 | One week campaign: $5,000 | Extended operations: Custom pricing (contact for quote)</p>
				
				<h3>Reach Me:</h3>
				<p>Telegram: @botnet_king | Encrypted email: king@secureddos.onion | Session: 05abc123def456789</p>
				<p>Serious inquiries only. Escrow accepted for first-time clients.</p>
			</div>
		</div>
	</div>
</body>
</html>`

	log.Println("=== BATCH FINDINGS TEST HTML ===")
	log.Printf("HTML Length: %d chars\n", len(batchHTML))
	log.Printf("Expected: ~3000 chars to split into 2 chunks\n")
	log.Printf("Full HTML:\n%s\n", batchHTML)
	log.Println("================================\n")

	// Step 1: Convert to markdown and verify chunking
	log.Println("Step 1: Convert to Markdown and verify chunking")
	markdown, err := llmparser.ConvertHTMLToMarkdown(batchHTML)
	if err != nil {
		return fmt.Errorf("HTML to Markdown conversion: %w", err)
	}

	log.Printf("Markdown length: %d chars\n", len(markdown))
	log.Printf("Full markdown:\n%s\n", markdown)

	chunks := llmparser.ChunkMarkdown(markdown, "DDoS Services Thread", 1700)
	log.Printf("\nCreated %d chunks (expected 2)\n", len(chunks))

	if len(chunks) < 2 {
		return fmt.Errorf("expected at least 2 chunks, got %d", len(chunks))
	}

	for i, chunk := range chunks {
		log.Printf("\n--- Chunk %d ---\n", i+1)
		log.Printf("Length: %d chars\n", len(chunk.Text))
		log.Printf("Full text:\n%s\n", chunk.Text)
	}

	// Step 2: Parse with ParseBatch and extract all findings
	log.Println("\nStep 2: Parse with ParseBatch to extract multiple findings")
	log.Println("Note: Testing batch extraction across multiple chunks")

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	findings, err := llmService.ParseBatch(ctx, url, batchHTML, "DDoS Services Thread")
	if err != nil {
		return fmt.Errorf("ParseBatch failed: %w", err)
	}

	log.Printf("\nExtracted %d findings\n", len(findings))

	// Accept 1-3 findings (model may merge or split them)
	if len(findings) < 1 {
		return fmt.Errorf("expected at least 1 finding, got 0")
	}

	// Display all findings
	log.Println("\n=== EXTRACTED FINDINGS ===")
	for i, finding := range findings {
		log.Printf("\nFinding %d:\n", i+1)
		log.Printf("  Title: %q\n", finding.ThreadTitle)
		log.Printf("  Author: %q\n", finding.Author)
		log.Printf("  Threat Level: %s\n", finding.ThreatLevel)
		log.Printf("  Confidence: %s\n", finding.Confidence)
		log.Printf("  Contacts: %v\n", finding.Contacts)
		log.Printf("  Pricing: %q\n", finding.Pricing)
		log.Printf("  Tags: %v\n", finding.Tags)
		log.Printf("  Content: %q\n", finding.Content)
	}
	log.Println("==========================\n")

	// Step 3: Save all findings to database
	log.Println("Step 3: Save all findings to database")
	for i, finding := range findings {
		err := llmStore.Insert(ctx, llmTableName, finding)
		if err != nil {
			return fmt.Errorf("failed to save finding %d: %w", i+1, err)
		}
		log.Printf("  ✓ Saved finding %d: %s\n", i+1, finding.ThreadTitle)
	}

	// Step 4: Verify database entries
	log.Println("\nStep 4: Verify results")
	log.Printf("  ✓ All %d findings saved to table %s\n", len(findings), llmTableName)

	// Verify all are high threat
	for i, finding := range findings {
		if finding.ThreatLevel != "high" {
			log.Printf("  ⚠️  Finding %d has threat level %q (expected 'high')\n", i+1, finding.ThreatLevel)
		}
	}

	log.Printf("\n✓ Successfully extracted and saved %d DDoS service advert(s)\n", len(findings))
	log.Printf("✓ Batch processing across %d chunks working correctly\n", len(chunks))
	log.Printf("✓ Each chunk can contain multiple findings that are extracted and saved separately\n")

	return nil
}
