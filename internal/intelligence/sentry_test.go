package intelligence

import (
	"testing"

	"github.com/kyree/darkweb-intel-pipeline/internal/extractor"
)

func TestShouldAnalyze_CriticalThreatSingle(t *testing.T) {
	// Case 1: Single mention of critical threat keyword
	text := `
		Welcome to our forum.
		We offer premium ransomware services.
		Contact us for more information.
	`

	iocs := extractor.HardIOCs{
		CryptoWallets: []extractor.CryptoWallet{},
		Emails:        []string{},
		IPAddresses:   []string{},
		Telegram:      []string{},
		OnionLinks:    []string{},
	}

	decision := ShouldAnalyze(text, iocs)

	if !decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=true for 'ransomware', got false")
	}

	expectedScore := 1 * 50 // 1 occurrence * weight 50
	if decision.Score != expectedScore {
		t.Errorf("Expected score=%d (1 ransomware * 50), got %d", expectedScore, decision.Score)
	}

	if !contains(decision.Reason, "Critical Threat") {
		t.Errorf("Expected reason to mention 'Critical Threat', got: %s", decision.Reason)
	}

	t.Logf("✓ Critical Threat Single Test Passed: %s", decision.Reason)
}

func TestShouldAnalyze_DensityScoring(t *testing.T) {
	// Case 2: Multiple mentions of same keyword should increase score (density)
	text := `
		Our ddos service is the best ddos platform.
		We provide ddos attacks with ddos protection.
		Contact us for ddos services.
	`

	iocs := extractor.HardIOCs{}

	decision := ShouldAnalyze(text, iocs)

	if !decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=true for multiple 'ddos', got false")
	}

	// 5 occurrences of "ddos" * weight 20 = 100, but capped at MaxScore 100
	expectedScore := 100
	if decision.Score != expectedScore {
		t.Errorf("Expected score=%d (capped at High Interest max), got %d", expectedScore, decision.Score)
	}

	t.Logf("✓ Density Scoring Test Passed: %s", decision.Reason)
}

func TestShouldAnalyze_CategoryCapping(t *testing.T) {
	// Case 3: Excessive mentions should be capped per category
	text := `
		buy buy buy buy buy buy buy buy buy buy
		buy buy buy buy buy buy buy buy buy buy
	`

	iocs := extractor.HardIOCs{}

	decision := ShouldAnalyze(text, iocs)

	// 20 occurrences * weight 1 = 20, but capped at MaxScore 10
	expectedScore := 10
	if decision.Score != expectedScore {
		t.Errorf("Expected score=%d (capped at Commerce max), got %d", expectedScore, decision.Score)
	}

	// Below threshold of 50, should not trigger
	if decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=false (score %d < 50), got true", decision.Score)
	}

	t.Logf("✓ Category Capping Test Passed: %s (correctly capped and below threshold)", decision.Reason)
}

func TestShouldAnalyze_CryptoWalletIOC(t *testing.T) {
	// Case 4: Crypto wallet should give 30 points (updated from 20)
	text := `This is a normal page without any threat keywords.`

	iocs := extractor.HardIOCs{
		CryptoWallets: []extractor.CryptoWallet{
			{Type: "BTC", Address: "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa"},
		},
		Emails:      []string{},
		IPAddresses: []string{},
		Telegram:    []string{},
		OnionLinks:  []string{},
	}

	decision := ShouldAnalyze(text, iocs)

	expectedScore := 30 // 1 wallet * 30 points
	if decision.Score != expectedScore {
		t.Errorf("Expected score=%d for 1 wallet, got %d", expectedScore, decision.Score)
	}

	// Below threshold of 50
	if decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=false (score %d < 50), got true", decision.Score)
	}

	t.Logf("✓ Crypto Wallet IOC Test Passed: %s (below threshold)", decision.Reason)
}

func TestShouldAnalyze_MultipleWallets(t *testing.T) {
	// Case 5: Multiple wallets should trigger (2 wallets = 60 points)
	text := `Multiple payment addresses available`

	iocs := extractor.HardIOCs{
		CryptoWallets: []extractor.CryptoWallet{
			{Type: "BTC", Address: "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa"},
			{Type: "ETH", Address: "0x742d35Cc6634C0532925a3b844Bc9e7595f0bEb"},
		},
		Emails:      []string{},
		IPAddresses: []string{},
		Telegram:    []string{},
		OnionLinks:  []string{},
	}

	decision := ShouldAnalyze(text, iocs)

	// 2 wallets * 30 = 60, plus "payment" keyword (commerce) = 1
	expectedScore := 61
	if decision.Score != expectedScore {
		t.Errorf("Expected score=%d for 2 wallets + payment keyword, got %d", expectedScore, decision.Score)
	}

	if !decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=true (score %d >= 50), got false", decision.Score)
	}

	t.Logf("✓ Multiple Wallets Test Passed: %s", decision.Reason)
}

func TestShouldAnalyze_IPAddress(t *testing.T) {
	// Case 6: IP address should give 30 points (updated from 20)
	text := "Target server: 192.168.1.1"

	iocs := extractor.HardIOCs{
		CryptoWallets: []extractor.CryptoWallet{},
		Emails:        []string{},
		IPAddresses:   []string{"192.168.1.1"},
		Telegram:      []string{},
		OnionLinks:    []string{},
	}

	decision := ShouldAnalyze(text, iocs)

	expectedScore := 30
	if decision.Score != expectedScore {
		t.Errorf("Expected score=%d for 1 IP, got %d", expectedScore, decision.Score)
	}

	// Below threshold of 50
	if decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=false (score %d < 50), got true", decision.Score)
	}

	t.Logf("✓ IP Address Test Passed: %s (below threshold)", decision.Reason)
}

func TestShouldAnalyze_CombinedScoring(t *testing.T) {
	// Case 7: Keywords + IOCs should add up
	text := `
		Our ransomware service accepts payment.
		We also offer ddos attacks.
		Contact for pricing.
	`

	iocs := extractor.HardIOCs{
		CryptoWallets: []extractor.CryptoWallet{
			{Type: "BTC", Address: "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa"},
		},
		IPAddresses: []string{"1.1.1.1"},
	}

	decision := ShouldAnalyze(text, iocs)

	// Critical: ransomware(1*50=50)
	// High Interest: ddos(1*20) + attack(1*20) = 40
	// Commerce: payment(1*1) = 1
	// IOCs: wallet(30) + IP(30) = 60
	// Total: 50 + 40 + 1 + 60 = 151
	expectedScore := 151
	if decision.Score != expectedScore {
		t.Errorf("Expected score=%d (50 Critical + 40 High + 1 Commerce + 60 IOC), got %d", expectedScore, decision.Score)
	}

	if !decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=true (score %d >= 50), got false", decision.Score)
	}

	t.Logf("✓ Combined Scoring Test Passed: %s", decision.Reason)
}

func TestShouldAnalyze_EmailsExcluded(t *testing.T) {
	// Case 8: Emails should NOT contribute to score in new system
	text := `Welcome to our site. Contact: admin@example.com`

	iocs := extractor.HardIOCs{
		Emails: []string{"admin@example.com"},
	}

	decision := ShouldAnalyze(text, iocs)

	if decision.Score != 0 {
		t.Errorf("Expected score=0 (emails excluded), got %d", decision.Score)
	}

	if decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=false (emails don't count), got true")
	}

	t.Logf("✓ Emails Excluded Test Passed: %s", decision.Reason)
}

func TestShouldAnalyze_OnionLinksExcluded(t *testing.T) {
	// Case 9: Onion links should NOT contribute to score
	text := `Visit our marketplace at http://example123456.onion`

	iocs := extractor.HardIOCs{
		OnionLinks: []string{"http://example123456.onion"},
	}

	decision := ShouldAnalyze(text, iocs)

	if decision.Score != 0 {
		t.Errorf("Expected score=0 (onion links excluded), got %d", decision.Score)
	}

	if decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=false (onion links don't count), got true")
	}

	t.Logf("✓ Onion Links Excluded Test Passed: %s", decision.Reason)
}

func TestShouldAnalyze_ThresholdExactly50(t *testing.T) {
	// Case 10: Exactly threshold should trigger
	text := `Our ransomware tool is available.`

	iocs := extractor.HardIOCs{}

	decision := ShouldAnalyze(text, iocs)

	// 1 ransomware * 50 = exactly 50
	expectedScore := 50
	if decision.Score != expectedScore {
		t.Errorf("Expected score=%d, got %d", expectedScore, decision.Score)
	}

	if !decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=true (score %d >= 50), got false", decision.Score)
	}

	t.Logf("✓ Threshold Exactly 50 Test Passed: %s", decision.Reason)
}

func TestShouldAnalyze_MultiCategoryDensity(t *testing.T) {
	// Case 11: Multiple categories with different densities
	text := `
		leak leak leak database database
		buy sell price usd btc
	`

	iocs := extractor.HardIOCs{}

	decision := ShouldAnalyze(text, iocs)

	// High Interest: leak(3) + database(2) = 5 * 20 = 100 (capped at 100)
	// Commerce: buy(1) + sell(1) + price(1) + usd(1) + btc(1) = 5 * 1 = 5 (under cap of 10)
	// Total: 100 + 5 = 105
	expectedScore := 105
	if decision.Score != expectedScore {
		t.Errorf("Expected score=%d (100 High Interest + 5 Commerce), got %d", expectedScore, decision.Score)
	}

	if !decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=true (score %d >= 50), got false", decision.Score)
	}

	t.Logf("✓ Multi-Category Density Test Passed: %s", decision.Reason)
}

// Helper function
func contains(s, substr string) bool {
	return len(s) > 0 && len(substr) > 0 && (s == substr || len(s) >= len(substr) && (s[:len(substr)] == substr || s[len(s)-len(substr):] == substr || containsMiddle(s, substr)))
}

func containsMiddle(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
