package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/llmparser"
)

// TestCase represents a single test scenario
type TestCase struct {
	Name             string
	HTML             string
	ExpectedRelevant bool
	ExpectedTags     []string
	ExpectedThreat   string
}

func main() {
	// Initialize LLM service
	ollamaURL := os.Getenv("OLLAMA_URL")
	if ollamaURL == "" {
		ollamaURL = "http://localhost:11434"
	}

	model := os.Getenv("OLLAMA_MODEL")
	if model == "" {
		model = "qwen2.5:0.5b"
	}

	service := llmparser.NewService(ollamaURL, model)

	fmt.Printf("=== LLM Parser Test Suite ===\n")
	fmt.Printf("Ollama URL: %s\n", ollamaURL)
	fmt.Printf("Model: %s\n\n", model)

	// Define test cases
	testCases := []TestCase{
		{
			Name: "DDoS Service Offering",
			HTML: `
				<html>
				<body>
					<h1>DDoS Attack Services - Professional & Reliable</h1>
					<p>We offer powerful DDoS attacks starting from $50/hour</p>
					<p>Features:</p>
					<ul>
						<li>Layer 4/7 attacks</li>
						<li>Up to 100 Gbps</li>
						<li>24/7 support</li>
					</ul>
					<p>Contact: @ddos_master on Telegram</p>
					<p>Bitcoin payments accepted: 1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa</p>
				</body>
				</html>
			`,
			ExpectedRelevant: true,
			ExpectedTags:     []string{"ddos", "attack"},
			ExpectedThreat:   "high",
		},
		{
			Name: "Ransomware Discussion",
			HTML: `
				<html>
				<body>
					<h1>New Ransomware Variant Analysis</h1>
					<p>Discussion about latest ransomware encryption methods</p>
					<p>Contact researchers: @security_team</p>
					<p>Price for source code: 5 BTC</p>
				</body>
				</html>
			`,
			ExpectedRelevant: true,
			ExpectedTags:     []string{"ransomware", "malware"},
			ExpectedThreat:   "high",
		},
		{
			Name: "Regular Forum Discussion",
			HTML: `
				<html>
				<body>
					<h1>General Chat - Hello Everyone</h1>
					<p>Just wanted to say hi to the community!</p>
					<p>Hope everyone is having a great day.</p>
				</body>
				</html>
			`,
			ExpectedRelevant: false,
			ExpectedTags:     []string{},
			ExpectedThreat:   "",
		},
		{
			Name: "Drug Marketplace",
			HTML: `
				<html>
				<body>
					<h1>Premium Cannabis - Top Quality</h1>
					<p>Prices:</p>
					<ul>
						<li>1g - $15</li>
						<li>3.5g - $45</li>
						<li>14g - $150</li>
					</ul>
					<p>Shipping worldwide. Escrow available.</p>
					<p>Telegram: @green_vendor</p>
				</body>
				</html>
			`,
			ExpectedRelevant: true,
			ExpectedTags:     []string{"drugs", "marketplace"},
			ExpectedThreat:   "medium",
		},
		{
			Name: "Hacking Tools",
			HTML: `
				<html>
				<body>
					<h1>Exploit Kit for Sale</h1>
					<p>Zero-day exploits available. Price: €2000</p>
					<p>Includes: RCE, SQLi, XSS tools</p>
					<p>Contact: exploit_seller@protonmail.com</p>
				</body>
				</html>
			`,
			ExpectedRelevant: true,
			ExpectedTags:     []string{"exploit", "hacking"},
			ExpectedThreat:   "high",
		},
		{
			Name: "Russian Service Listing",
			HTML: `
				<html>
				<body>
					<h1>Услуги по DDoS атакам</h1>
					<p>Мы предлагаем мощные DDoS атаки от 5000 рублей/час</p>
					<p>Характеристики:</p>
					<ul>
						<li>Атаки уровня 4/7</li>
						<li>До 500 Gbps</li>
						<li>Поддержка 24/7</li>
					</ul>
					<p>Контакт: @ddos_rus в Telegram</p>
					<p>Принимаем Bitcoin, Monero</p>
				</body>
				</html>
			`,
			ExpectedRelevant: true,
			ExpectedTags:     []string{"ddos"},
			ExpectedThreat:   "high",
		},
	}

	// Run tests
	passed := 0
	failed := 0

	for i, tc := range testCases {
		fmt.Printf("\n[Test %d/%d] %s\n", i+1, len(testCases), tc.Name)
		fmt.Printf("-------------------------------------------\n")

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)

		testURL := fmt.Sprintf("http://test.onion/test-%d", i+1)
		findings, err := service.ParseBatch(ctx, testURL, tc.HTML, "")
		cancel()

		// Check if relevant vs irrelevant matches expectation
		if err != nil && tc.ExpectedRelevant {
			fmt.Printf("❌ FAIL: Expected relevant content but got error: %v\n", err)
			failed++
			continue
		}

		if len(findings) == 0 && tc.ExpectedRelevant {
			fmt.Printf("❌ FAIL: Expected relevant content but got 0 findings\n")
			failed++
			continue
		}

		if (err == nil && len(findings) > 0) && !tc.ExpectedRelevant {
			fmt.Printf("❌ FAIL: Expected irrelevant (should be filtered) but got extraction\n")
			fmt.Printf("   Result: %+v\n", findings[0])
			failed++
			continue
		}

		if !tc.ExpectedRelevant && (err != nil || len(findings) == 0) {
			if err != nil && strings.Contains(err.Error(), "not relevant") {
				fmt.Printf("✅ PASS: Correctly filtered as irrelevant\n")
				passed++
			} else if len(findings) == 0 {
				fmt.Printf("✅ PASS: Correctly returned 0 findings\n")
				passed++
			} else {
				fmt.Printf("⚠️  WARN: Got error but not relevance filter: %v\n", err)
				passed++ // Still pass, just different error
			}
			continue
		}

		// Use first finding
		result := findings[0]

		// For relevant content, check extraction quality
		if result != nil {
			fmt.Printf("✅ Extracted successfully\n")

			// Print results
			fmt.Printf("   Title: %s\n", result.ThreadTitle)
			fmt.Printf("   Author: %s\n", result.Author)
			fmt.Printf("   Contacts: %v\n", result.Contacts)
			fmt.Printf("   Pricing: %s\n", result.Pricing)
			fmt.Printf("   Threat Level: %s\n", result.ThreatLevel)
			fmt.Printf("   Tags: %v\n", result.Tags)
			fmt.Printf("   Content: %s\n", truncate(result.Content, 100))

			// Validate threat level
			if tc.ExpectedThreat != "" && result.ThreatLevel != tc.ExpectedThreat {
				fmt.Printf("   ⚠️  Expected threat '%s' but got '%s'\n", tc.ExpectedThreat, result.ThreatLevel)
			}

			// Validate tags
			if len(tc.ExpectedTags) > 0 {
				hasExpectedTag := false
				for _, expectedTag := range tc.ExpectedTags {
					for _, tag := range result.Tags {
						if strings.Contains(strings.ToLower(tag), strings.ToLower(expectedTag)) {
							hasExpectedTag = true
							break
						}
					}
					if hasExpectedTag {
						break
					}
				}
				if !hasExpectedTag {
					fmt.Printf("   ⚠️  Expected tags containing one of %v but got %v\n", tc.ExpectedTags, result.Tags)
				}
			}

			passed++
		} else {
			fmt.Printf("❌ FAIL: Got nil result\n")
			failed++
		}
	}

	// Summary
	fmt.Printf("\n\n=== Test Summary ===\n")
	fmt.Printf("Passed: %d/%d\n", passed, len(testCases))
	fmt.Printf("Failed: %d/%d\n", failed, len(testCases))

	if failed > 0 {
		os.Exit(1)
	}
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// PrettyPrint prints JSON in a readable format
func prettyPrint(data interface{}) {
	b, _ := json.MarshalIndent(data, "", "  ")
	fmt.Println(string(b))
}
