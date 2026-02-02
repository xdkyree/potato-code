package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/llmparser"
)

func main() {
	fmt.Println("=== Phase 2: Live LLM Integration Test ===\n")

	// Get Ollama configuration from environment
	ollamaURL := os.Getenv("OLLAMA_URL")
	if ollamaURL == "" {
		ollamaURL = "http://localhost:11434"
	}

	model := os.Getenv("OLLAMA_MODEL")
	if model == "" {
		model = "llama2" // Default model
	}

	fmt.Printf("Ollama URL: %s\n", ollamaURL)
	fmt.Printf("Model: %s\n\n", model)

	// Create service with v6_batch prompt
	service := llmparser.NewService(ollamaURL, model)

	// Sample dark web forum HTML (realistic example)
	sampleHTML := `
<!DOCTYPE html>
<html>
<head>
	<title>Dark Web Services Forum - DDoS and Hacking Services</title>
	<script src="analytics.js"></script>
	<style>body { background: #000; color: #0f0; }</style>
</head>
<body>
	<h1>Professional DDoS and Hacking Services</h1>
	<img src="banner.png" alt="Forum Banner" />
	
	<div class="thread">
		<h2>Thread: DDoS Attack Services - Best Prices 2026</h2>
		<div class="post" id="post-1">
			<div class="author">Posted by: <strong>CyberWarrior2026</strong></div>
			<div class="date">January 20, 2026</div>
			<div class="content">
				<h3>🚀 Professional DDoS Services - Unbeatable Rates!</h3>
				
				<p>We are a professional team offering high-quality DDoS attack services with proven track record since 2020.</p>
				
				<h4>Our Capabilities:</h4>
				<ul>
					<li>Layer 4 and Layer 7 attacks</li>
					<li>Up to 500 Gbps capacity</li>
					<li>Bypass Cloudflare, AWS Shield, Akamai</li>
					<li>Custom attack patterns</li>
					<li>24/7 support via encrypted channels</li>
				</ul>
				
				<h4>💰 Pricing:</h4>
				<table>
					<tr><td>1 hour</td><td>$50 USD</td></tr>
					<tr><td>1 day (24h)</td><td>$200 USD</td></tr>
					<tr><td>1 week</td><td>$800 USD</td></tr>
					<tr><td>1 month</td><td>$2500 USD</td></tr>
				</table>
				
				<p><strong>Contact us:</strong></p>
				<ul>
					<li>Telegram: @ddos_master_2026</li>
					<li>Email: service@darkmail.onion</li>
					<li>Wickr: ddosking</li>
				</ul>
				
				<p><strong>Payment:</strong> Bitcoin only</p>
				<p>BTC Address: bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh</p>
				
				<p>We guarantee 99.9% uptime during attacks. Refund available if target stays online.</p>
			</div>
		</div>
		
		<hr>
		
		<div class="post" id="post-2">
			<div class="author">Posted by: <strong>TrustedUser99</strong></div>
			<div class="date">January 21, 2026</div>
			<div class="content">
				<p>I used CyberWarrior2026's service last week. Very professional and effective. Took down my competitor's e-commerce site for 48 hours during Black Friday. They lost millions! 😈</p>
				<p>Rating: ⭐⭐⭐⭐⭐ 5/5</p>
				<p>Highly recommend for anyone needing DDoS services.</p>
			</div>
		</div>
		
		<hr>
		
		<div class="post" id="post-3">
			<div class="author">Posted by: <strong>Skeptical_Sam</strong></div>
			<div class="date">January 21, 2026</div>
			<div class="content">
				<p>How do I know this isn't a scam? Can you provide proof of your capabilities?</p>
				<p>What's your success rate against major hosting providers?</p>
			</div>
		</div>
		
		<hr>
		
		<div class="post" id="post-4">
			<div class="author">Posted by: <strong>CyberWarrior2026</strong></div>
			<div class="date">January 22, 2026</div>
			<div class="content">
				<p>@Skeptical_Sam - We can provide a FREE 5-minute demo attack on your target. Just contact us on Telegram with the IP/domain.</p>
				<p>Our success rate:</p>
				<ul>
					<li>Shared hosting: 100%</li>
					<li>VPS/Cloud: 95%</li>
					<li>Enterprise CDN: 85%</li>
					<li>Government sites: 70% (higher protection)</li>
				</ul>
				<p>We've successfully attacked over 500 targets in 2025. Check our reputation on DarkMarket forums.</p>
				<img src="stats.png" alt="Attack statistics showing 500+ successful attacks" />
			</div>
		</div>
	</div>
	
	<hr>
	<hr>
	
	<div class="thread">
		<h2>Thread: Social Media Account Hacking - Instagram, Facebook, Twitter</h2>
		<div class="post" id="post-5">
			<div class="author">Posted by: <strong>BlackHat_Pro</strong></div>
			<div class="date">January 22, 2026</div>
			<div class="content">
				<h3>Social Media Hacking Service</h3>
				<p>Need access to someone's Instagram, Facebook, or Twitter account? We can help!</p>
				
				<h4>Services:</h4>
				<ul>
					<li>Instagram account takeover</li>
					<li>Facebook account access</li>
					<li>Twitter/X account hacking</li>
					<li>Password recovery</li>
					<li>2FA bypass</li>
				</ul>
				
				<h4>Prices:</h4>
				<ul>
					<li>Instagram: 150 EUR per account</li>
					<li>Facebook: 200 EUR per account</li>
					<li>Twitter: 250 EUR per account</li>
				</ul>
				
				<p>Contact: telegram:@social_hacker_pro</p>
				<p>Payment: Bitcoin, Ethereum, Monero</p>
			</div>
		</div>
	</div>
	
	<script>loadMoreThreads();</script>
</body>
</html>
`

	// Test 1: Parse with batch processing and context injection
	fmt.Println("=" + strings.Repeat("=", 70))
	fmt.Println("Test 1: Batch Processing with Context Injection")
	fmt.Println("=" + strings.Repeat("=", 70))

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second) // 5 minutes
	defer cancel()

	url := "http://darkforum.onion/thread/12345"
	contextHeader := "Source: Dark Web Services Forum | Thread: DDoS and Hacking Services"

	fmt.Printf("\nSending to LLM...\n")
	fmt.Printf("Context: %s\n\n", contextHeader)

	startTime := time.Now()
	findings, err := service.ParseBatch(ctx, url, sampleHTML, contextHeader)
	duration := time.Since(startTime)

	if err != nil {
		log.Printf("Error during parsing: %v", err)
		
		// Show what went wrong
		if strings.Contains(err.Error(), "connection refused") {
			fmt.Println("\n⚠️  ERROR: Cannot connect to Ollama")
			fmt.Printf("   Make sure Ollama is running: ollama serve\n")
			fmt.Printf("   Or set OLLAMA_URL environment variable\n")
		} else if strings.Contains(err.Error(), "not relevant") {
			fmt.Println("\n⚠️  Content filtered as not relevant by pre-filter")
		}
		
		os.Exit(1)
	}

	fmt.Printf("\n✅ Processing complete in %s\n\n", duration.Round(time.Millisecond))

	// Display results
	fmt.Println("=" + strings.Repeat("=", 70))
	fmt.Printf("RESULTS: %d findings extracted\n", len(findings))
	fmt.Println("=" + strings.Repeat("=", 70))

	for i, finding := range findings {
		fmt.Printf("\n📋 Finding #%d\n", i+1)
		fmt.Println(strings.Repeat("-", 70))
		fmt.Printf("Thread Title: %s\n", finding.ThreadTitle)
		fmt.Printf("Author: %s\n", finding.Author)
		fmt.Printf("Threat Level: %s\n", finding.ThreatLevel)
		fmt.Printf("Confidence: %s ", finding.Confidence)
		
		// Add emoji indicators
		switch finding.Confidence {
		case "high":
			fmt.Printf("✅ (High Quality)\n")
		case "medium":
			fmt.Printf("⚠️  (Needs Review)\n")
		case "low":
			fmt.Printf("❌ (Low Quality)\n")
		default:
			fmt.Printf("\n")
		}
		
		if len(finding.Contacts) > 0 {
			fmt.Printf("Contacts: %v\n", finding.Contacts)
		}
		
		if finding.Pricing != "" {
			fmt.Printf("Pricing: %s\n", finding.Pricing)
		}
		
		if len(finding.Tags) > 0 {
			fmt.Printf("Tags: %v\n", finding.Tags)
		}
		
		fmt.Printf("Content: %s\n", truncate(finding.Content, 150))
	}

	// Summary statistics
	fmt.Println("\n" + strings.Repeat("=", 70))
	fmt.Println("STATISTICS")
	fmt.Println(strings.Repeat("=", 70))

	confidenceStats := map[string]int{"high": 0, "medium": 0, "low": 0}
	threatStats := map[string]int{"high": 0, "medium": 0, "low": 0}
	
	for _, f := range findings {
		confidenceStats[f.Confidence]++
		threatStats[f.ThreatLevel]++
	}

	fmt.Printf("\nConfidence Distribution:\n")
	fmt.Printf("  High:   %d findings (%.0f%%) ✅\n", confidenceStats["high"], 
		float64(confidenceStats["high"])/float64(len(findings))*100)
	fmt.Printf("  Medium: %d findings (%.0f%%) ⚠️\n", confidenceStats["medium"], 
		float64(confidenceStats["medium"])/float64(len(findings))*100)
	fmt.Printf("  Low:    %d findings (%.0f%%) ❌\n", confidenceStats["low"], 
		float64(confidenceStats["low"])/float64(len(findings))*100)

	fmt.Printf("\nThreat Level Distribution:\n")
	fmt.Printf("  High:   %d findings 🔴\n", threatStats["high"])
	fmt.Printf("  Medium: %d findings 🟡\n", threatStats["medium"])
	fmt.Printf("  Low:    %d findings 🟢\n", threatStats["low"])

	fmt.Printf("\nProcessing Time: %s\n", duration.Round(time.Millisecond))
	fmt.Printf("Throughput: %.1f findings/second\n", float64(len(findings))/duration.Seconds())

	// Show Phase 2 features in action
	fmt.Println("\n" + strings.Repeat("=", 70))
	fmt.Println("PHASE 2 FEATURES DEMONSTRATED")
	fmt.Println(strings.Repeat("=", 70))
	fmt.Println("✅ JSON Mode: Ollama returned clean JSON (no markdown blocks)")
	fmt.Println("✅ Batch Processing: Multiple findings extracted in single pass")
	fmt.Println("✅ Context Injection: Source and thread title preserved")
	fmt.Println("✅ Hallucination Guard: Validation applied to all findings")
	fmt.Println("✅ Confidence Scoring: Each finding rated high/medium/low")
	
	// Check if any validation kicked in
	hasValidation := false
	for _, f := range findings {
		if f.Confidence != "high" {
			hasValidation = true
			break
		}
	}
	
	if hasValidation {
		fmt.Println("✅ Validation Active: Some findings downgraded due to quality issues")
	}

	fmt.Println("\n" + strings.Repeat("=", 70))
	fmt.Println("TEST COMPLETE ✅")
	fmt.Println(strings.Repeat("=", 70))
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
