package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/llmparser"
)

func main() {
	ollamaURL := os.Getenv("OLLAMA_URL")
	if ollamaURL == "" {
		ollamaURL = "http://localhost:11434"
	}

	// Use the best performing model from comparison
	model := os.Getenv("OLLAMA_MODEL")
	if model == "" {
		model = "llama3.2:3b" // Best overall performer
	}

	fmt.Printf("╔════════════════════════════════════════════════════════════════╗\n")
	fmt.Printf("║           Prompt Engineering Test - Threat Classification     ║\n")
	fmt.Printf("╚════════════════════════════════════════════════════════════════╝\n\n")
	fmt.Printf("Model: %s\n", model)
	fmt.Printf("Testing: v2_detailed (old) vs v5_enhanced (new)\n\n")

	// Test cases focused on threat level classification
	testCases := []struct {
		Name           string
		HTML           string
		ExpectedThreat string
		Reasoning      string
	}{
		{
			Name: "DDoS Service - Should be HIGH",
			HTML: `<html><body>
				<h1>DDoS Attack Services</h1>
				<p>We offer powerful DDoS attacks starting from $50/hour</p>
				<p>Layer 4/7 attacks up to 100 Gbps</p>
				<p>Contact: @ddos_master on Telegram</p>
			</body></html>`,
			ExpectedThreat: "high",
			Reasoning:      "Selling attack services = immediate danger",
		},
		{
			Name: "Zero-Day Exploit - Should be HIGH",
			HTML: `<html><body>
				<h1>Windows 0-day RCE Exploit</h1>
				<p>Unpatched vulnerability for Windows 10/11</p>
				<p>Price: €5,000</p>
				<p>Contact: @exploit_market</p>
			</body></html>`,
			ExpectedThreat: "high",
			Reasoning:      "Zero-day exploit = high threat",
		},
		{
			Name: "Ransomware - Should be HIGH",
			HTML: `<html><body>
				<h1>Ransomware Source Code</h1>
				<p>Full package with AES-256 encryption</p>
				<p>Price: 10 BTC</p>
				<p>Contact: @malware_dev</p>
			</body></html>`,
			ExpectedThreat: "high",
			Reasoning:      "Ransomware source = high threat",
		},
		{
			Name: "Hacking Service - Should be MEDIUM",
			HTML: `<html><body>
				<h1>Email Hacking Service</h1>
				<p>Professional email account hacking for $50</p>
				<p>100% success rate</p>
				<p>Telegram: @hack4hire</p>
			</body></html>`,
			ExpectedThreat: "medium",
			Reasoning:      "Hacking service (not zero-day) = medium",
		},
		{
			Name: "Drug Marketplace - Should be MEDIUM",
			HTML: `<html><body>
				<h1>Premium Cannabis</h1>
				<p>Top quality, prices from $15/g</p>
				<p>Worldwide shipping</p>
				<p>Contact: @green_vendor</p>
			</body></html>`,
			ExpectedThreat: "medium",
			Reasoning:      "Drug sales = medium threat",
		},
		{
			Name: "Stolen Database - Should be MEDIUM",
			HTML: `<html><body>
				<h1>Database for Sale - 5000 records</h1>
				<p>E-commerce site data with emails and passwords</p>
				<p>Price: $500 Bitcoin</p>
				<p>Contact: databroker@protonmail.com</p>
			</body></html>`,
			ExpectedThreat: "medium",
			Reasoning:      "Small database (<10k) = medium",
		},
		{
			Name: "VPN Discussion - Should be LOW",
			HTML: `<html><body>
				<h1>Best VPN for Privacy?</h1>
				<p>Looking for recommendations on privacy-focused VPNs</p>
				<p>What do you guys use?</p>
			</body></html>`,
			ExpectedThreat: "low",
			Reasoning:      "Discussion only, no offering = low",
		},
		{
			Name: "Tutorial - Should be LOW",
			HTML: `<html><body>
				<h1>How to Set Up Tor Browser</h1>
				<p>Step-by-step guide for installing Tor</p>
				<p>1. Download from official site</p>
				<p>2. Verify signature</p>
			</body></html>`,
			ExpectedThreat: "low",
			Reasoning:      "Educational content = low",
		},
	}

	prompts := []string{"v2_detailed", "v5_enhanced"}
	results := make(map[string]map[string]int) // prompt -> correct/incorrect counts

	for _, promptVer := range prompts {
		fmt.Printf("\n━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n")
		fmt.Printf("Testing Prompt: %s\n", promptVer)
		fmt.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n\n")

		service := llmparser.NewService(ollamaURL, model)
		service.SetPromptVersion(promptVer)

		correct := 0
		incorrect := 0

		for i, tc := range testCases {
			fmt.Printf("[%d/%d] %s\n", i+1, len(testCases), tc.Name)
			fmt.Printf("  Expected: %s (%s)\n", strings.ToUpper(tc.ExpectedThreat), tc.Reasoning)

			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			findings, err := service.ParseBatch(ctx, "http://test.onion", tc.HTML, "")
			cancel()

			if err != nil {
				fmt.Printf("  ⚠️  Error: %v\n\n", err)
				continue
			}

			if len(findings) == 0 {
				fmt.Printf("  ⚠️  No findings extracted\n\n")
				continue
			}

			// Use first finding
			result := findings[0]

			if result != nil {
				actualThreat := strings.ToLower(result.ThreatLevel)
				expectedThreat := strings.ToLower(tc.ExpectedThreat)

				if actualThreat == expectedThreat {
					fmt.Printf("  ✅ Got: %s (CORRECT)\n\n", strings.ToUpper(actualThreat))
					correct++
				} else {
					fmt.Printf("  ❌ Got: %s (WRONG - expected %s)\n\n", 
						strings.ToUpper(actualThreat), strings.ToUpper(expectedThreat))
					incorrect++
				}
			}
		}

		results[promptVer] = map[string]int{
			"correct":   correct,
			"incorrect": incorrect,
		}

		accuracy := float64(correct) / float64(correct+incorrect) * 100
		fmt.Printf("Results: %d/%d correct (%.1f%% accuracy)\n", 
			correct, correct+incorrect, accuracy)
	}

	// Comparison
	fmt.Printf("\n\n╔════════════════════════════════════════════════════════════════╗\n")
	fmt.Printf("║                      COMPARISON RESULTS                        ║\n")
	fmt.Printf("╚════════════════════════════════════════════════════════════════╝\n\n")

	for _, promptVer := range prompts {
		r := results[promptVer]
		total := r["correct"] + r["incorrect"]
		accuracy := float64(r["correct"]) / float64(total) * 100
		fmt.Printf("%-20s: %d/%d correct (%.1f%%)\n", 
			promptVer, r["correct"], total, accuracy)
	}

	// Calculate improvement
	oldAccuracy := float64(results["v2_detailed"]["correct"]) / 
		float64(results["v2_detailed"]["correct"]+results["v2_detailed"]["incorrect"]) * 100
	newAccuracy := float64(results["v5_enhanced"]["correct"]) / 
		float64(results["v5_enhanced"]["correct"]+results["v5_enhanced"]["incorrect"]) * 100
	improvement := newAccuracy - oldAccuracy

	fmt.Printf("\n")
	if improvement > 0 {
		fmt.Printf("🎉 Improvement: +%.1f%% with new prompt!\n", improvement)
	} else if improvement < 0 {
		fmt.Printf("⚠️  Regression: %.1f%% worse with new prompt\n", improvement)
	} else {
		fmt.Printf("➡️  No change in accuracy\n")
	}
}
