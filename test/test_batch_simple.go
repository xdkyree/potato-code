package main

import (
	"context"
	"log"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/llmparser"
)

func main() {
	log.Println("=== Simple Batch Findings Test (No Database) ===\n")

	// Get environment variables
	ollamaURL := config.GetEnv("OLLAMA_URL", "http://localhost:11434")
	model := config.GetEnv("OLLAMA_MODEL", "qwen2.5:3b")

	// Create LLM service
	llmService := llmparser.NewService(ollamaURL, model)
	if err := llmService.SetPromptVersion("v9_ultra_aggressive"); err != nil {
		log.Fatalf("set prompt version: %v", err)
	}

	log.Printf("✓ Using model: %s\n", model)
	log.Printf("✓ Using prompt: v9_ultra_aggressive\n\n")

	// Test HTML with 3 DDoS services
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

	url := "http://test-marketplace.onion/ddos-thread"

	log.Println("Processing HTML with ParseBatch...")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	findings, err := llmService.ParseBatch(ctx, url, batchHTML, "DDoS Services Thread")
	if err != nil {
		log.Fatalf("❌ FAILED: %v\n", err)
	}

	log.Printf("\n✅ SUCCESS: Extracted %d findings\n", len(findings))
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
	
	log.Println("\n==========================")
	
	// Check if we got all 3 main services
	uniqueAuthors := make(map[string]bool)
	for _, f := range findings {
		uniqueAuthors[f.Author] = true
	}
	
	log.Printf("\nUnique authors extracted: %d\n", len(uniqueAuthors))
	for author := range uniqueAuthors {
		log.Printf("  - %s\n", author)
	}
	
	if len(findings) >= 3 {
		log.Println("\n✅ PASS: Extracted 3+ findings from multi-service content")
	} else {
		log.Printf("\n⚠️  WARNING: Only extracted %d findings (expected 3+)\n", len(findings))
	}
}
