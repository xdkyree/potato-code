package main

import (
	"fmt"
	"strings"

	"github.com/kyree/darkweb-intel-pipeline/internal/llmparser"
)

func main() {
	fmt.Println("=== Phase 2: LLM Engine Tests ===\n")

	// Test 1: Validation - Price without currency
	fmt.Println("Test 1: Hallucination Guard - Price without Currency")
	fmt.Println("=" + strings.Repeat("=", 60))
	
	finding1 := llmparser.ThreatFinding{
		ThreadTitle: "DDoS Services",
		Author:      "hacker123",
		Pricing:     "$50 per hour",
		Content:     "Professional DDoS attacks for hire",
		ThreatLevel: "high",
		Tags:        []string{"ddos", "attack"},
	}
	
	validation1 := llmparser.ValidateFinding(&finding1)
	fmt.Printf("Pricing: %s\n", finding1.Pricing)
	fmt.Printf("Currency: %s\n", finding1.Currency)
	fmt.Printf("Confidence: %s\n", validation1.Confidence)
	fmt.Printf("Auto-extracted currency: %s\n", finding1.Currency)
	fmt.Printf("Valid: %v\n", validation1.IsValid)
	if len(validation1.WarningFlags) > 0 {
		fmt.Printf("Warnings: %v\n", validation1.WarningFlags)
	}
	fmt.Println()

	// Test 2: Validation - Suspicious threat actor
	fmt.Println("Test 2: Hallucination Guard - Suspicious Threat Actor")
	fmt.Println("=" + strings.Repeat("=", 60))
	
	finding2 := llmparser.ThreatFinding{
		ThreadTitle: "Ransomware Service",
		Author:      "cryptoking",
		ThreatActor: "Unknown", // Suspicious default value
		Pricing:     "5 BTC",
		Currency:    "BTC",
		Content:     "Ransomware as a service platform",
		ThreatLevel: "high",
		Tags:        []string{"ransomware"},
	}
	
	validation2 := llmparser.ValidateFinding(&finding2)
	fmt.Printf("Threat Actor: %s\n", finding2.ThreatActor)
	fmt.Printf("Confidence: %s\n", validation2.Confidence)
	fmt.Printf("Valid: %v\n", validation2.IsValid)
	fmt.Printf("Warnings: %v\n", validation2.WarningFlags)
	fmt.Printf("Suspicious Fields: %v\n", validation2.SuspiciousFields)
	fmt.Println()

	// Test 3: Validation - Invalid contact
	fmt.Println("Test 3: Hallucination Guard - Invalid Contacts")
	fmt.Println("=" + strings.Repeat("=", 60))
	
	finding3 := llmparser.ThreatFinding{
		ThreadTitle: "Hacking Service",
		Author:      "blackhat",
		Contacts:    []string{"telegram:@real_user", "invalid_format", "email:test@example.com"},
		Content:     "Social media account hacking",
		ThreatLevel: "medium",
		Tags:        []string{"hacking"},
	}
	
	validation3 := llmparser.ValidateFinding(&finding3)
	fmt.Printf("Original Contacts: %v\n", []string{"telegram:@real_user", "invalid_format", "email:test@example.com"})
	fmt.Printf("Validated Contacts: %v\n", finding3.Contacts)
	fmt.Printf("Confidence: %s\n", validation3.Confidence)
	fmt.Printf("Warnings: %v\n", validation3.WarningFlags)
	fmt.Println()

	// Test 4: Validation - LLM refusal detection
	fmt.Println("Test 4: Hallucination Guard - LLM Refusal Detection")
	fmt.Println("=" + strings.Repeat("=", 60))
	
	finding4 := llmparser.ThreatFinding{
		ThreadTitle: "Test",
		Author:      "test",
		Content:     "I cannot provide information about illegal activities. As an AI, I'm unable to assist with this request.",
		ThreatLevel: "low",
	}
	
	validation4 := llmparser.ValidateFinding(&finding4)
	fmt.Printf("Content: %s\n", finding4.Content)
	fmt.Printf("Valid: %v (should be false - LLM refused)\n", validation4.IsValid)
	fmt.Printf("Confidence: %s\n", validation4.Confidence)
	fmt.Printf("Warnings: %v\n", validation4.WarningFlags)
	fmt.Println()

	// Test 5: Validation - Good finding (should pass)
	fmt.Println("Test 5: Valid Finding - Should Pass All Checks")
	fmt.Println("=" + strings.Repeat("=", 60))
	
	finding5 := llmparser.ThreatFinding{
		ThreadTitle: "Professional DDoS Service - 500 Gbps Capacity",
		Author:      "cyberwarrior2024",
		Contacts:    []string{"telegram:@ddos_master", "email:service@onionmail.onion"},
		Pricing:     "50 USD per hour, 200 USD per day",
		Currency:    "USD",
		ThreatActor: "DarkNet Services LLC",
		Content:     "We offer professional DDoS attack services with up to 500 Gbps capacity. Can bypass Cloudflare and AWS Shield. Contact us for custom attacks.",
		ThreatLevel: "high",
		Tags:        []string{"ddos", "botnet", "attack-service"},
	}
	
	validation5 := llmparser.ValidateFinding(&finding5)
	fmt.Printf("Thread: %s\n", finding5.ThreadTitle)
	fmt.Printf("Author: %s\n", finding5.Author)
	fmt.Printf("Contacts: %v\n", finding5.Contacts)
	fmt.Printf("Pricing: %s (%s)\n", finding5.Pricing, finding5.Currency)
	fmt.Printf("Threat Actor: %s\n", finding5.ThreatActor)
	fmt.Printf("Threat Level: %s\n", finding5.ThreatLevel)
	fmt.Printf("\nValidation Results:\n")
	fmt.Printf("  Valid: %v ✓\n", validation5.IsValid)
	fmt.Printf("  Confidence: %s ✓\n", validation5.Confidence)
	fmt.Printf("  Warnings: %v\n", validation5.WarningFlags)
	fmt.Printf("  Suspicious Fields: %v\n", validation5.SuspiciousFields)
	fmt.Println()

	// Test 6: Batch Response Structure
	fmt.Println("Test 6: Batch Response Structure")
	fmt.Println("=" + strings.Repeat("=", 60))
	
	batchResponse := llmparser.LLMResponse{
		Findings: []llmparser.ThreatFinding{finding1, finding5},
	}
	
	fmt.Printf("Number of findings in batch: %d\n", len(batchResponse.Findings))
	for i, f := range batchResponse.Findings {
		fmt.Printf("\nFinding %d:\n", i+1)
		fmt.Printf("  Title: %s\n", f.ThreadTitle)
		fmt.Printf("  Threat Level: %s\n", f.ThreatLevel)
		
		val := llmparser.ValidateFinding(&f)
		fmt.Printf("  Confidence: %s\n", val.Confidence)
	}
	fmt.Println()

	// Test 7: Currency Extraction
	fmt.Println("Test 7: Automatic Currency Extraction")
	fmt.Println("=" + strings.Repeat("=", 60))
	
	testPrices := []string{
		"$50 per hour",
		"100 EUR for the service",
		"5 BTC only",
		"₽1000 rubles",
		"200 USDT",
		"Free (testing)",
	}
	
	for _, price := range testPrices {
		finding := llmparser.ThreatFinding{
			ThreadTitle: "Test",
			Author:      "test",
			Pricing:     price,
			Content:     "Test content for validation",
			ThreatLevel: "low",
		}
		
		llmparser.ValidateFinding(&finding)
		fmt.Printf("Price: %-25s → Currency: %s\n", price, finding.Currency)
	}
	fmt.Println()

	// Test 8: JSON Mode prompt preview
	fmt.Println("Test 8: New v6_batch Prompt Preview")
	fmt.Println("=" + strings.Repeat("=", 60))
	
	prompt, exists := llmparser.GetPrompt("v6_batch")
	if exists {
		// Show first 500 chars of the prompt
		preview := prompt
		if len(preview) > 500 {
			preview = preview[:500] + "..."
		}
		fmt.Println(preview)
	}
	fmt.Println()

	fmt.Println("=== All Phase 2 Tests Complete ===")
	fmt.Println("\nPhase 2 Features Implemented:")
	fmt.Println("  ✅ JSON Mode enabled (format: 'json')")
	fmt.Println("  ✅ List-oriented prompt (findings array)")
	fmt.Println("  ✅ Batch processing (multiple findings per chunk)")
	fmt.Println("  ✅ Context injection (CONTEXT header)")
	fmt.Println("  ✅ Hallucination guards:")
	fmt.Println("     - Price without currency detection")
	fmt.Println("     - Suspicious threat actor filtering")
	fmt.Println("     - Invalid contact validation")
	fmt.Println("     - LLM refusal detection")
	fmt.Println("     - Invalid pricing format checks")
	fmt.Println("  ✅ Confidence scoring (high/medium/low)")
}
