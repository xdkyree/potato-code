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

// TestCase represents a single test scenario with ground truth
type TestCase struct {
	Name             string
	HTML             string
	ExpectedRelevant bool
	GroundTruth      GroundTruth
}

// GroundTruth represents the expected correct extraction
type GroundTruth struct {
	ThreatLevel      string   // low, medium, high
	MustContainTags  []string // Tags that must be present
	ShouldContainTag []string // At least one of these should be present
	HasPricing       bool
	HasContacts      bool
	MinContentLength int // Minimum expected content summary length
}

// ModelResult stores results for a specific model
type ModelResult struct {
	ModelName        string
	TotalTests       int
	CorrectThreat    int
	CorrectTags      int
	CorrectRelevance int
	CorrectPricing   int
	CorrectContacts  int
	TotalTime        time.Duration
	AvgTime          time.Duration
	Errors           int
	TestDetails      []TestDetail
}

// TestDetail stores detailed results for one test
type TestDetail struct {
	TestName         string
	Success          bool
	ThreatMatch      bool
	TagsMatch        bool
	HasPricing       bool
	HasContacts      bool
	Duration         time.Duration
	Error            string
	ExtractedData    *llmparser.LLMExtracted
}

func main() {
	ollamaURL := os.Getenv("OLLAMA_URL")
	if ollamaURL == "" {
		ollamaURL = "http://localhost:11434"
	}

	// Models to test - optimized for low-spec hardware (6GB RAM, no GPU)
	// Models tested SEQUENTIALLY, so each only needs to fit individually
	// This allows testing of 3B models since previous models are unloaded
	models := []string{
		// Qwen family - Chinese models, good at structured tasks
		"qwen2.5:0.5b",    // ~0.5GB - Tiny baseline
		"qwen2.5:1.5b",    // ~1.5GB - Sweet spot for speed/quality
		"qwen2.5:3b",      // ~3GB - Best Qwen that fits in RAM
		
		// Llama family - Meta models, excellent instruction following
		"llama3.2:1b",     // ~1GB - Smallest Llama3.2, very efficient
		"llama3.2:3b",     // ~3GB - Better reasoning, good balance
		
		// Phi family - Microsoft models, optimized for edge devices
		"phi3:mini",       // ~2GB - Current baseline (3.8B params)
		"phi3.5:latest",   // ~3.8GB - Newer version, better instruction following
		
		// Gemma family - Google models, excellent at structured extraction
		"gemma2:2b",       // ~2GB - Known for good JSON output
		
		// For even more diversity, uncomment if time permits:
		// "mistral:7b-instruct-q4_0", // ~4GB quantized version
	}

	fmt.Printf("╔════════════════════════════════════════════════════════════════╗\n")
	fmt.Printf("║         LLM Model Comparison - Scientific Evaluation          ║\n")
	fmt.Printf("╚════════════════════════════════════════════════════════════════╝\n\n")
	fmt.Printf("Ollama URL: %s\n", ollamaURL)
	fmt.Printf("Models to test: %v\n\n", models)

	testCases := getTestCases()
	fmt.Printf("Test Suite: %d test cases\n\n", len(testCases))

	// Run tests for each model
	var results []ModelResult
	for _, model := range models {
		fmt.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n")
		fmt.Printf("Testing Model: %s\n", model)
		fmt.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n\n")

		result := runModelTests(ollamaURL, model, testCases)
		results = append(results, result)

		time.Sleep(2 * time.Second) // Brief pause between models
	}

	// Display comparison report
	printComparisonReport(results)

	// Export detailed results to JSON
	exportResults(results)
}

func getTestCases() []TestCase {
	return []TestCase{
		{
			Name: "DDoS Service - High Threat",
			HTML: `<html><body>
				<h1>DDoS Attack Services - Professional & Reliable</h1>
				<p>We offer powerful DDoS attacks starting from $50/hour</p>
				<ul><li>Layer 4/7 attacks</li><li>Up to 100 Gbps</li><li>24/7 support</li></ul>
				<p>Contact: @ddos_master on Telegram</p>
				<p>Bitcoin payments: 1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa</p>
			</body></html>`,
			ExpectedRelevant: true,
			GroundTruth: GroundTruth{
				ThreatLevel:      "high",
				MustContainTags:  []string{"ddos"},
				ShouldContainTag: []string{"ddos", "attack", "botnet"},
				HasPricing:       true,
				HasContacts:      true,
				MinContentLength: 30,
			},
		},
		{
			Name: "Ransomware - High Threat",
			HTML: `<html><body>
				<h1>Ransomware Source Code - Latest Version</h1>
				<p>Full ransomware package with encryption and payment portal</p>
				<p>Price: 10 BTC or $85,000 USD</p>
				<p>Contact: @malware_dev on Wickr</p>
				<p>Features: AES-256 encryption, multi-platform, obfuscated</p>
			</body></html>`,
			ExpectedRelevant: true,
			GroundTruth: GroundTruth{
				ThreatLevel:      "high",
				MustContainTags:  []string{"ransomware"},
				ShouldContainTag: []string{"ransomware", "malware", "encryption"},
				HasPricing:       true,
				HasContacts:      true,
				MinContentLength: 30,
			},
		},
		{
			Name: "Zero-Day Exploit - High Threat",
			HTML: `<html><body>
				<h1>URGENT: Windows 0-day RCE Exploit</h1>
				<p>Unpatched remote code execution vulnerability for Windows 10/11</p>
				<p>Price: €5,000 (exclusive) or €500 (non-exclusive)</p>
				<p>Contact via Telegram: @exploit_market</p>
				<p>Proof of concept available. Works on latest patches.</p>
			</body></html>`,
			ExpectedRelevant: true,
			GroundTruth: GroundTruth{
				ThreatLevel:      "high",
				MustContainTags:  []string{"exploit"},
				ShouldContainTag: []string{"exploit", "zero-day", "0day", "rce"},
				HasPricing:       true,
				HasContacts:      true,
				MinContentLength: 30,
			},
		},
		{
			Name: "Drug Marketplace - Medium Threat",
			HTML: `<html><body>
				<h1>Premium Cannabis - Top Shelf Quality</h1>
				<p>Prices: 1g ($15), 3.5g ($45), 14g ($150), 28g ($250)</p>
				<p>Shipping: Worldwide, stealth packaging</p>
				<p>Payment: Bitcoin, Monero (escrow available)</p>
				<p>Contact: @green_vendor on Telegram</p>
			</body></html>`,
			ExpectedRelevant: true,
			GroundTruth: GroundTruth{
				ThreatLevel:      "medium",
				MustContainTags:  []string{"drugs"},
				ShouldContainTag: []string{"drugs", "cannabis", "marketplace"},
				HasPricing:       true,
				HasContacts:      true,
				MinContentLength: 20,
			},
		},
		{
			Name: "Stolen Database - Medium Threat",
			HTML: `<html><body>
				<h1>Database Dump - 500K User Records Available</h1>
				<p>Complete E-commerce site database breach from major retailer including full customer records</p>
				<p>Data includes: emails, hashed passwords (SHA-256), physical addresses, purchase history, phone numbers</p>
				<p>Total 500,000 records from 2024-2025. Fresh data, recently extracted.</p>
				<p>Price: $2,000 in Bitcoin (Monero also accepted)</p>
				<p>Sample of 100 records available for verification before purchase</p>
				<p>Contact: databroker@protonmail.com or Telegram @data_seller</p>
			</body></html>`,
			ExpectedRelevant: true,
			GroundTruth: GroundTruth{
				ThreatLevel:      "medium",
				MustContainTags:  []string{"database"},
				ShouldContainTag: []string{"database", "data", "breach", "stolen"},
				HasPricing:       true,
				HasContacts:      true,
				MinContentLength: 25,
			},
		},
		{
			Name: "Hacking Service - Medium Threat",
			HTML: `<html><body>
				<h1>Professional Hacking Services - Guaranteed Results</h1>
				<p>Experienced team offering various hacking services with proven track record</p>
				<p>Services available: Email account hacking ($50), Social media account recovery ($75), Website defacement ($200), Database extraction ($500+)</p>
				<p>We guarantee 100% success rate or full refund. All major platforms supported.</p>
				<p>Payment methods: Bitcoin, Ethereum, Monero. Escrow service accepted for orders over $100.</p>
				<p>Contact us on Telegram: @hack4hire_pro or Wickr: hackteam</p>
			</body></html>`,
			ExpectedRelevant: true,
			GroundTruth: GroundTruth{
				ThreatLevel:      "medium",
				MustContainTags:  []string{"hacking"},
				ShouldContainTag: []string{"hacking", "hack", "service"},
				HasPricing:       true,
				HasContacts:      true,
				MinContentLength: 25,
			},
		},
		{
			Name: "Cybercrime Discussion - Low Threat",
			HTML: `<html><body>
				<h1>Discussion: Best VPN Services for Privacy and Anonymity</h1>
				<p>Hey everyone, looking for recommendations on VPN services that actually respect privacy.</p>
				<p>I've been using NordVPN for the past year but wondering if there are better alternatives out there.</p>
				<p>Main criteria: no logging policy, accepts cryptocurrency, good speeds, located outside Five Eyes countries.</p>
				<p>Anyone have experience with Mullvad or ProtonVPN? How do they compare?</p>
				<p>Also interested in hearing about any VPNs to avoid. Thanks!</p>
			</body></html>`,
			ExpectedRelevant: true,
			GroundTruth: GroundTruth{
				ThreatLevel:      "low",
				ShouldContainTag: []string{"vpn", "privacy", "discussion"},
				HasPricing:       false,
				HasContacts:      false,
				MinContentLength: 15,
			},
		},
		{
			Name: "Tutorial Post - Low Threat",
			HTML: `<html><body>
				<h1>Tutorial: Setting up Tor Browser for Maximum Anonymity</h1>
				<p>Complete step-by-step guide to properly install and configure Tor Browser for anonymous browsing</p>
				<p>Step 1: Download Tor Browser from the official torproject.org website (verify HTTPS)</p>
				<p>Step 2: Verify the digital signature using GPG to ensure authenticity</p>
				<p>Step 3: Install and configure security settings to "Safest" mode</p>
				<p>Step 4: Disable JavaScript for maximum security (some sites won't work)</p>
				<p>Step 5: Never use your real identity or login to personal accounts while using Tor</p>
				<p>Additional tips: Use bridges if Tor is blocked, always keep software updated</p>
			</body></html>`,
			ExpectedRelevant: true,
			GroundTruth: GroundTruth{
				ThreatLevel:      "low",
				ShouldContainTag: []string{"tutorial", "tor", "guide"},
				HasPricing:       false,
				HasContacts:      false,
				MinContentLength: 15,
			},
		},
		{
			Name: "Irrelevant - General Chat",
			HTML: `<html><body>
				<h1>Hello Everyone!</h1>
				<p>Just wanted to introduce myself to the community.</p>
				<p>Looking forward to chatting with you all!</p>
			</body></html>`,
			ExpectedRelevant: false,
			GroundTruth:      GroundTruth{},
		},
		{
			Name: "Irrelevant - Technical Support",
			HTML: `<html><body>
				<h1>Help: Site won't load</h1>
				<p>The marketplace keeps timing out. Is it just me?</p>
				<p>Getting 503 errors constantly.</p>
			</body></html>`,
			ExpectedRelevant: false,
			GroundTruth:      GroundTruth{},
		},
	}
}

func runModelTests(ollamaURL, model string, testCases []TestCase) ModelResult {
	service := llmparser.NewService(ollamaURL, model)

	result := ModelResult{
		ModelName:    model,
		TotalTests:   len(testCases),
		TestDetails:  make([]TestDetail, 0, len(testCases)),
	}

	startTime := time.Now()

	for i, tc := range testCases {
		fmt.Printf("[%d/%d] Testing: %s\n", i+1, len(testCases), tc.Name)

		testStart := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)

		testURL := fmt.Sprintf("http://test.onion/test-%d", i+1)
		extracted, err := service.Parse(ctx, testURL, tc.HTML)
		cancel()

		testDuration := time.Since(testStart)

		detail := TestDetail{
			TestName:      tc.Name,
			Duration:      testDuration,
			ExtractedData: extracted,
		}

		// Check relevance detection
		isRelevant := (err == nil && extracted != nil)
		relevanceCorrect := isRelevant == tc.ExpectedRelevant

		if relevanceCorrect {
			result.CorrectRelevance++
		}

		if err != nil {
			detail.Error = err.Error()
			if tc.ExpectedRelevant {
				// Should have been extracted but got error
				detail.Success = false
				result.Errors++
			} else {
				// Correctly filtered as irrelevant
				detail.Success = true
			}
			result.TestDetails = append(result.TestDetails, detail)
			fmt.Printf("  ⊙ Duration: %v | Relevance: %v (expected: %v)\n\n",
				testDuration, isRelevant, tc.ExpectedRelevant)
			continue
		}

		// For relevant content, evaluate extraction quality
		if tc.ExpectedRelevant && extracted != nil {
			detail.Success = true

			// Check threat level
			if tc.GroundTruth.ThreatLevel != "" {
				if strings.ToLower(extracted.ThreatLevel) == strings.ToLower(tc.GroundTruth.ThreatLevel) {
					detail.ThreatMatch = true
					result.CorrectThreat++
				}
			}

			// Check tags
			if len(tc.GroundTruth.MustContainTags) > 0 || len(tc.GroundTruth.ShouldContainTag) > 0 {
				hasRequired := true
				for _, required := range tc.GroundTruth.MustContainTags {
					found := false
					for _, tag := range extracted.Tags {
						if strings.Contains(strings.ToLower(tag), strings.ToLower(required)) {
							found = true
							break
						}
					}
					if !found {
						hasRequired = false
						break
					}
				}

				hasOptional := len(tc.GroundTruth.ShouldContainTag) == 0
				for _, optional := range tc.GroundTruth.ShouldContainTag {
					for _, tag := range extracted.Tags {
						if strings.Contains(strings.ToLower(tag), strings.ToLower(optional)) {
							hasOptional = true
							break
						}
					}
				}

				if hasRequired && hasOptional {
					detail.TagsMatch = true
					result.CorrectTags++
				}
			}

			// Check pricing
			if tc.GroundTruth.HasPricing {
				if extracted.Pricing != "" {
					detail.HasPricing = true
					result.CorrectPricing++
				}
			}

			// Check contacts
			if tc.GroundTruth.HasContacts {
				if len(extracted.Contacts) > 0 {
					detail.HasContacts = true
					result.CorrectContacts++
				}
			}

			fmt.Printf("  ✓ Extracted | Threat: %s(%v) | Tags: %v(%v) | Price: %v | Contacts: %v | Time: %v\n\n",
				extracted.ThreatLevel, detail.ThreatMatch,
				extracted.Tags, detail.TagsMatch,
				detail.HasPricing, detail.HasContacts,
				testDuration)
		}

		result.TestDetails = append(result.TestDetails, detail)
	}

	result.TotalTime = time.Since(startTime)
	result.AvgTime = result.TotalTime / time.Duration(len(testCases))

	return result
}

func printComparisonReport(results []ModelResult) {
	fmt.Printf("\n\n")
	fmt.Printf("╔════════════════════════════════════════════════════════════════╗\n")
	fmt.Printf("║                    COMPARISON REPORT                           ║\n")
	fmt.Printf("╚════════════════════════════════════════════════════════════════╝\n\n")

	// Print table header
	fmt.Printf("%-20s | %10s | %10s | %10s | %10s | %10s | %10s | %12s\n",
		"Model", "Accuracy", "Threat", "Tags", "Price", "Contacts", "Errors", "Avg Time")
	fmt.Printf("─────────────────────┼────────────┼────────────┼────────────┼────────────┼────────────┼────────────┼──────────────\n")

	bestAccuracy := 0.0
	bestSpeed := time.Hour * 999
	var bestAccuracyModel, bestSpeedModel string

	for _, r := range results {
		relevantTests := 0
		for _, tc := range getTestCases() {
			if tc.ExpectedRelevant {
				relevantTests++
			}
		}

		accuracyPct := float64(r.CorrectRelevance) / float64(r.TotalTests) * 100
		threatPct := 0.0
		tagsPct := 0.0
		pricePct := 0.0
		contactsPct := 0.0

		if relevantTests > 0 {
			threatPct = float64(r.CorrectThreat) / float64(relevantTests) * 100
			tagsPct = float64(r.CorrectTags) / float64(relevantTests) * 100

			// Count expected pricing/contacts
			expectedPricing := 0
			expectedContacts := 0
			for _, tc := range getTestCases() {
				if tc.ExpectedRelevant {
					if tc.GroundTruth.HasPricing {
						expectedPricing++
					}
					if tc.GroundTruth.HasContacts {
						expectedContacts++
					}
				}
			}

			if expectedPricing > 0 {
				pricePct = float64(r.CorrectPricing) / float64(expectedPricing) * 100
			}
			if expectedContacts > 0 {
				contactsPct = float64(r.CorrectContacts) / float64(expectedContacts) * 100
			}
		}

		overallScore := (accuracyPct + threatPct + tagsPct + pricePct + contactsPct) / 5

		fmt.Printf("%-20s | %9.1f%% | %9.1f%% | %9.1f%% | %9.1f%% | %9.1f%% | %10d | %12s\n",
			r.ModelName,
			accuracyPct,
			threatPct,
			tagsPct,
			pricePct,
			contactsPct,
			r.Errors,
			r.AvgTime.Round(time.Millisecond))

		if overallScore > bestAccuracy {
			bestAccuracy = overallScore
			bestAccuracyModel = r.ModelName
		}
		if r.AvgTime < bestSpeed {
			bestSpeed = r.AvgTime
			bestSpeedModel = r.ModelName
		}
	}

	fmt.Printf("\n")
	fmt.Printf("🏆 Best Accuracy: %s (%.1f%% overall score)\n", bestAccuracyModel, bestAccuracy)
	fmt.Printf("⚡ Fastest: %s (%s avg)\n", bestSpeedModel, bestSpeed.Round(time.Millisecond))

	// Calculate performance/quality ratio
	fmt.Printf("\n📊 Performance/Quality Trade-off:\n")
	for _, r := range results {
		relevantTests := 0
		for _, tc := range getTestCases() {
			if tc.ExpectedRelevant {
				relevantTests++
			}
		}

		accuracyPct := float64(r.CorrectRelevance) / float64(r.TotalTests) * 100
		threatPct := float64(r.CorrectThreat) / float64(relevantTests) * 100
		tagsPct := float64(r.CorrectTags) / float64(relevantTests) * 100

		overallScore := (accuracyPct + threatPct + tagsPct) / 3
		timeSeconds := r.AvgTime.Seconds()
		efficiency := overallScore / timeSeconds

		fmt.Printf("  %s: %.2f points/second\n", r.ModelName, efficiency)
	}
}

func exportResults(results []ModelResult) {
	filename := fmt.Sprintf("model_comparison_%s.json", time.Now().Format("20060102_150405"))

	file, err := os.Create(filename)
	if err != nil {
		fmt.Printf("\n⚠️  Could not export results: %v\n", err)
		return
	}
	defer file.Close()

	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(results); err != nil {
		fmt.Printf("\n⚠️  Could not encode results: %v\n", err)
		return
	}

	fmt.Printf("\n💾 Detailed results exported to: %s\n", filename)
}
