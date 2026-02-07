package intelligence

import (
	"testing"

	"github.com/kyree/darkweb-intel-pipeline/internal/extractor"
)

func TestShouldAnalyze_KeywordOverride(t *testing.T) {
	// Case 1: Page with NO wallets/emails, but contains "stresser" keyword
	text := `
		Welcome to our forum.
		We offer premium stresser services.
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
		t.Errorf("Expected ShouldAnalyze=true for keyword 'stresser', got false")
	}

	if decision.Score != 500 {
		t.Errorf("Expected keyword match score=500 (no IOCs), got %d", decision.Score)
	}

	if decision.IOCScore != 0 {
		t.Errorf("Expected IOCScore=0, got %d", decision.IOCScore)
	}

	if !contains(decision.Reason, "stresser") {
		t.Errorf("Expected reason to mention 'stresser', got: %s", decision.Reason)
	}

	t.Logf("✓ Keyword Override Test Passed: %s (Score: %d)", decision.Reason, decision.Score)
}

func TestShouldAnalyze_ScoreTrigger(t *testing.T) {
	// Case 2: Page with NO keywords, but has a Bitcoin wallet (20 points)
	text := `
		This is a normal page without any threat keywords.
		Just some general content here.
	`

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

	if !decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=true for crypto wallet (score=20), got false")
	}

	if decision.Score != 20 {
		t.Errorf("Expected score=20 for 1 wallet, got %d", decision.Score)
	}

	if !contains(decision.Reason, "Wallets") {
		t.Errorf("Expected reason to mention 'Wallets', got: %s", decision.Reason)
	}

	t.Logf("✓ Score Trigger Test Passed: %s", decision.Reason)
}

func TestShouldAnalyze_Noise(t *testing.T) {
	// Case 3: Page with just a footer email (2 points) - NOISE
	text := `
		Welcome to our site.
		Footer: admin@onion.com
	`

	iocs := extractor.HardIOCs{
		CryptoWallets: []extractor.CryptoWallet{},
		Emails:        []string{"admin@onion.com"},
		IPAddresses:   []string{},
		Telegram:      []string{},
		OnionLinks:    []string{},
	}

	decision := ShouldAnalyze(text, iocs)

	if decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=false for noise (score=2), got true")
	}

	if decision.Score != 2 {
		t.Errorf("Expected score=2 for 1 email, got %d", decision.Score)
	}

	t.Logf("✓ Noise Filter Test Passed: %s (Correctly rejected)", decision.Reason)
}

func TestShouldAnalyze_MultipleIndicators(t *testing.T) {
	// Multiple low-value indicators that sum to threshold
	text := `
		Buy our service for $99.
		Contact via email or telegram.
	`

	iocs := extractor.HardIOCs{
		CryptoWallets: []extractor.CryptoWallet{},
		Emails:        []string{"seller@example.com"},
		IPAddresses:   []string{},
		Telegram:      []string{"@seller123"},
		OnionLinks:    []string{},
	}

	decision := ShouldAnalyze(text, iocs)

	// Score: Email(2) + Telegram(2) + "buy"(2) + "$"(2) = 8 points (below 20)
	expectedScore := 8
	if decision.Score != expectedScore {
		t.Errorf("Expected score=%d, got %d", expectedScore, decision.Score)
	}

	if decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=false (score=%d < 20), got true", decision.Score)
	}

	t.Logf("✓ Multiple Indicators Test Passed: %s (score=%d)", decision.Reason, decision.Score)
}

func TestShouldAnalyze_IPAddress(t *testing.T) {
	// IP address should give 20 points
	text := "Target server: 192.168.1.1"

	iocs := extractor.HardIOCs{
		CryptoWallets: []extractor.CryptoWallet{},
		Emails:        []string{},
		IPAddresses:   []string{"192.168.1.1"},
		Telegram:      []string{},
		OnionLinks:    []string{},
	}

	decision := ShouldAnalyze(text, iocs)

	if !decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=true for IP address (score=20), got false")
	}

	if decision.Score != 20 {
		t.Errorf("Expected score=20 for 1 IP, got %d", decision.Score)
	}

	t.Logf("✓ IP Address Test Passed: %s", decision.Reason)
}

func TestShouldAnalyze_CaseInsensitive(t *testing.T) {
	// Keyword in uppercase should still match
	text := "We offer DDOS protection services"

	iocs := extractor.HardIOCs{}

	decision := ShouldAnalyze(text, iocs)

	if !decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=true for uppercase 'DDOS', got false")
	}

	t.Logf("✓ Case Insensitive Test Passed: %s", decision.Reason)
}

func TestShouldAnalyze_RussianKeywords(t *testing.T) {
	// Russian keywords should trigger
	text := "Наш сервис предлагает ддос атаки"

	iocs := extractor.HardIOCs{}

	decision := ShouldAnalyze(text, iocs)

	if !decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=true for Russian 'ддос', got false")
	}

	t.Logf("✓ Russian Keywords Test Passed: %s", decision.Reason)
}

func TestShouldAnalyze_KeywordWithIOCs(t *testing.T) {
	// Subscribed keyword with IOCs should combine scores
	text := "Check out our ddos service with Bitcoin payments"

	iocs := extractor.HardIOCs{
		CryptoWallets: []extractor.CryptoWallet{
			{Type: "BTC", Address: "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa"},
			{Type: "BTC", Address: "3J98t1WpEZ73CNmYviecrnyiWrnqRhWNLy"},
		},
		Emails:      []string{},
		IPAddresses: []string{},
		Telegram:    []string{},
		OnionLinks:  []string{},
	}

	decision := ShouldAnalyze(text, iocs)

	expectedIOCScore := 2 * 20 // 2 wallets
	expectedTotalScore := 500 + expectedIOCScore

	if !decision.ShouldAnalyze {
		t.Errorf("Expected ShouldAnalyze=true for keyword + IOCs, got false")
	}

	if decision.IOCScore != expectedIOCScore {
		t.Errorf("Expected IOCScore=%d, got %d", expectedIOCScore, decision.IOCScore)
	}

	if decision.Score != expectedTotalScore {
		t.Errorf("Expected total score=%d (500 base + %d IOC), got %d", expectedTotalScore, expectedIOCScore, decision.Score)
	}

	t.Logf("✓ Keyword With IOCs Test Passed: %s (Total: %d = 500 + %d IOC)", decision.Reason, decision.Score, decision.IOCScore)
}

func TestShouldAnalyze_HighIOCDifferentiation(t *testing.T) {
	// High IOC content should be properly scored without artificial caps
	text := "Multiple payment addresses available"

	wallets := make([]extractor.CryptoWallet, 30)
	for i := 0; i < 30; i++ {
		wallets[i] = extractor.CryptoWallet{Type: "BTC", Address: "addr" + string(rune(i))}
	}

	iocs := extractor.HardIOCs{
		CryptoWallets: wallets,
		Emails:        []string{},
		IPAddresses:   []string{"1.1.1.1", "2.2.2.2"},
		Telegram:      []string{},
		OnionLinks:    []string{},
	}

	decision := ShouldAnalyze(text, iocs)

	expectedIOCScore := 30*20 + 2*20 // 30 wallets + 2 IPs
	if decision.IOCScore != expectedIOCScore {
		t.Errorf("Expected IOCScore=%d, got %d", expectedIOCScore, decision.IOCScore)
	}

	if decision.Score != expectedIOCScore {
		t.Errorf("Expected score=%d for high IOC content, got %d", expectedIOCScore, decision.Score)
	}

	t.Logf("✓ High IOC Differentiation Test Passed: Score=%d for %d IOC indicators", decision.Score, 32)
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
