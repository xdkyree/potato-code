package llmparser

import (
	"regexp"
	"strings"
	"time"
)

// ValidateFinding applies hallucination guards to a threat finding
// Detects common LLM mistakes like invented prices, suspicious actors, etc.
func ValidateFinding(finding *ThreatFinding) ValidationResult {
	result := ValidationResult{
		IsValid:          true,
		Confidence:       "high",
		WarningFlags:     []string{},
		SuspiciousFields: []string{},
	}

	// Guard 1: Price without currency
	if finding.Price != "" && finding.Currency == "" {
		// Try to extract currency from pricing string
		currency := extractCurrency(finding.Price)
		if currency == "" {
			result.Confidence = downgradeTo(result.Confidence, "medium")
			result.WarningFlags = append(result.WarningFlags, "price_without_currency")
			result.SuspiciousFields = append(result.SuspiciousFields, "price")
		} else {
			// Auto-populate currency if found in pricing string
			finding.Currency = currency
		}
	}

	// Guard 2: Suspicious vendor names (common LLM placeholders - REJECT these)
	if finding.Vendor != "" {
		genericVendors := []string{
			"user", "username", "admin", "administrator", "anonymous",
			"poster", "seller", "buyer", "vendor", "member",
			"n/a", "not specified", "not mentioned", "unnamed", "unknown",
		}
		
		vendorLower := strings.ToLower(strings.TrimSpace(finding.Vendor))
		for _, generic := range genericVendors {
			if vendorLower == generic {
				// REJECT - this is likely a placeholder
				result.IsValid = false
				result.Confidence = "low"
				result.WarningFlags = append(result.WarningFlags, "placeholder_vendor")
				result.SuspiciousFields = append(result.SuspiciousFields, "vendor")
				return result
			}
		}
	}

	// Guard 3: Reject placeholder prices (like "$X" from example)
	if finding.Price != "" {
		placeholderPrices := []string{"$x", "x", "$xx", "xx", "xxx", "$xxx", "price", "amount"}
		priceLower := strings.ToLower(strings.TrimSpace(finding.Price))
		
		for _, placeholder := range placeholderPrices {
			if priceLower == placeholder {
				// Clear the placeholder price
				finding.Price = ""
				finding.Currency = ""
				result.WarningFlags = append(result.WarningFlags, "placeholder_price_removed")
				break
			}
		}
		
		if finding.Price != "" && !isValidPricing(finding.Price) {
			result.Confidence = downgradeTo(result.Confidence, "low")
			result.WarningFlags = append(result.WarningFlags, "invalid_pricing_format")
			result.SuspiciousFields = append(result.SuspiciousFields, "price")
		}
	}

	// Guard 4: Empty or too short title
	if finding.Title == "" || len(finding.Title) < 3 {
		result.IsValid = false
		result.WarningFlags = append(result.WarningFlags, "missing_title")
		return result
	}

	// Guard 5: Threat level must be valid
	validLevels := map[string]bool{"low": true, "medium": true, "high": true}
	if finding.ThreatLevel != "" && !validLevels[strings.ToLower(finding.ThreatLevel)] {
		result.Confidence = downgradeTo(result.Confidence, "low")
		result.WarningFlags = append(result.WarningFlags, "invalid_threat_level")
		finding.ThreatLevel = "low" // Default to low if invalid
	}

	// Guard 6: Contact validation (reject placeholders like @x)
	if len(finding.Contacts) > 0 {
		validContacts := []string{}
		for _, contact := range finding.Contacts {
			// Check for placeholder contacts
			contactLower := strings.ToLower(contact)
			if strings.Contains(contactLower, "@x") || contactLower == "telegram:x" || contactLower == "email:x" {
				result.WarningFlags = append(result.WarningFlags, "placeholder_contact_removed")
				continue // Skip placeholder
			}
			
			if isValidContact(contact) {
				validContacts = append(validContacts, contact)
			} else {
				result.Confidence = downgradeTo(result.Confidence, "medium")
				result.WarningFlags = append(result.WarningFlags, "invalid_contact_removed")
			}
		}
		finding.Contacts = validContacts
	}

	// Guard 7: Empty description
	if finding.Description == "" || len(finding.Description) < 10 {
		result.Confidence = downgradeTo(result.Confidence, "medium")
		result.WarningFlags = append(result.WarningFlags, "insufficient_description")
	}

	// Guard 8: Hallucination detection - check for "I cannot" or "As an AI" responses
	descLower := strings.ToLower(finding.Description)
	hallucinationPatterns := []string{
		"i cannot", "i can't", "as an ai", "i'm an ai", "i am an ai",
		"i don't have access", "i cannot access", "i apologize",
		"i'm sorry", "i am sorry", "i'm unable", "i am unable",
	}
	
	for _, pattern := range hallucinationPatterns {
		if strings.Contains(descLower, pattern) {
			result.IsValid = false
			result.Confidence = "low"
			result.WarningFlags = append(result.WarningFlags, "llm_refusal_detected")
			break
		}
	}

	return result
}

// extractCurrency attempts to find currency symbols or codes in a pricing string
func extractCurrency(pricing string) string {
	pricing = strings.ToLower(pricing)
	
	// Common currency patterns
	currencyMap := map[string]string{
		"$":    "USD",
		"€":    "EUR",
		"£":    "GBP",
		"₽":    "RUB",
		"¥":    "JPY",
		"btc":  "BTC",
		"eth":  "ETH",
		"xmr":  "XMR",
		"usdt": "USDT",
		"usdc": "USDC",
		"руб":  "RUB",
		"usd":  "USD",
		"eur":  "EUR",
	}

	for symbol, code := range currencyMap {
		if strings.Contains(pricing, symbol) {
			return code
		}
	}

	return ""
}

// isValidPricing checks if pricing string looks legitimate
func isValidPricing(pricing string) bool {
	pricing = strings.TrimSpace(pricing)
	
	// Empty is technically valid (optional field)
	if pricing == "" {
		return true
	}

	// Too short to be meaningful
	if len(pricing) < 2 {
		return false
	}

	// Generic/placeholder values
	invalidPatterns := []string{
		"not specified", "not mentioned", "n/a", "none", "unknown",
		"varies", "variable", "contact for price", "tbd",
	}
	
	pricingLower := strings.ToLower(pricing)
	for _, pattern := range invalidPatterns {
		if pricingLower == pattern {
			return false
		}
	}

	// Should contain at least one digit
	hasDigit := false
	for _, r := range pricing {
		if r >= '0' && r <= '9' {
			hasDigit = true
			break
		}
	}

	return hasDigit
}

// isValidContact validates contact information format
func isValidContact(contact string) bool {
	contact = strings.TrimSpace(contact)
	
	if contact == "" {
		return false
	}

	// Check for proper format (type:value)
	if !strings.Contains(contact, ":") {
		return false
	}

	parts := strings.SplitN(contact, ":", 2)
	if len(parts) != 2 {
		return false
	}

	contactType := strings.ToLower(strings.TrimSpace(parts[0]))
	contactValue := strings.TrimSpace(parts[1])

	// Validate contact value is not generic
	if contactValue == "" || contactValue == "unknown" || contactValue == "n/a" {
		return false
	}

	// Validate recognized contact types
	validTypes := map[string]bool{
		"telegram": true,
		"email":    true,
		"wickr":    true,
		"jabber":   true,
		"xmpp":     true,
		"tox":      true,
		"session":  true,
		"matrix":   true,
		"discord":  true,
		"icq":      true,
	}

	if !validTypes[contactType] {
		return false
	}

	// Basic format validation for specific types
	switch contactType {
	case "email":
		// Basic email validation
		emailPattern := regexp.MustCompile(`^[^@]+@[^@]+\.[^@]+$`)
		return emailPattern.MatchString(contactValue)
	case "telegram":
		// Telegram usernames start with @ or just username
		return len(contactValue) > 1
	}

	// Other contact types pass if they have reasonable length
	return len(contactValue) >= 3
}

// downgradeTo returns the lower of two confidence levels
func downgradeTo(current, newLevel string) string {
	levels := map[string]int{
		"high":   3,
		"medium": 2,
		"low":    1,
	}

	currentScore := levels[current]
	newScore := levels[newLevel]

	if newScore < currentScore {
		return newLevel
	}
	return current
}

// ConvertFindingToExtracted converts a ThreatFinding to LLMExtracted with validation
func ConvertFindingToExtracted(finding ThreatFinding, url string, validation ValidationResult) *LLMExtracted {
	return &LLMExtracted{
		URL:         url,
		ExtractedAt: time.Now(),
		ItemType:    finding.ItemType,
		Title:       finding.Title,
		Vendor:      finding.Vendor,
		Contacts:    finding.Contacts,
		Price:       finding.Price,
		Currency:    finding.Currency,
		Description: finding.Description,
		ThreatLevel: finding.ThreatLevel,
		ServiceType: finding.ServiceType,
		SourceChunk: finding.SourceChunk,
		Confidence:  validation.Confidence,
	}
}
