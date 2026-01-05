package extractor

import (
	"regexp"
	"strings"
)

// Compiled regex patterns for extraction
var (
	// Contact patterns
	TelegramPattern = regexp.MustCompile(`@([a-zA-Z0-9_]{5,32})`)
	EmailPattern    = regexp.MustCompile(`[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}`)
	OnionPattern    = regexp.MustCompile(`[a-z2-7]{16,56}\.onion`)
	URLPattern      = regexp.MustCompile(`https?://[^\s]+`)

	// Price patterns - matches "$150", "150$", "700 USD", etc.
	PricePattern = regexp.MustCompile(`(?i)(\$?\s*\d+[.,]?\d*\s*(?:\$|USD|usd|BTC|btc|EUR|eur))`)

	// Duration patterns
	DurationPattern = regexp.MustCompile(`(?i)(\d+)\s*(hour|hours|day|days|week|weeks|month|months)`)

	// Service keywords to identify type
	ServiceKeywords = []string{
		"ddos", "dos", "attack", "атака", "атаку",
		"hack", "взлом", "хакинг",
		"exploit", "vulnerability",
		"malware", "ransomware",
		"botnet", "trojan",
		"phishing", "spam",
		"carding", "fraud",
		"drugs", "weapons",
	}

	// Protection/target keywords
	TargetKeywords = []string{
		"cloudflare", "ddos-guard", "cloud-shield",
		"server", "website", "site", "сайт",
		"game server", "discord", "minecraft",
	}
)

// ExtractContacts finds all contact information in text
func ExtractContacts(text string) []Contact {
	var contacts []Contact

	// Telegram handles
	for _, match := range TelegramPattern.FindAllStringSubmatch(text, -1) {
		contacts = append(contacts, Contact{
			Type:  "telegram",
			Value: "@" + match[1],
		})
	}

	// Emails
	for _, match := range EmailPattern.FindAllString(text, -1) {
		contacts = append(contacts, Contact{
			Type:  "email",
			Value: match,
		})
	}

	// Onion addresses
	for _, match := range OnionPattern.FindAllString(text, -1) {
		contacts = append(contacts, Contact{
			Type:  "onion",
			Value: match,
		})
	}

	// URLs (excluding already matched onions)
	for _, match := range URLPattern.FindAllString(text, -1) {
		if !strings.Contains(match, ".onion") {
			contacts = append(contacts, Contact{
				Type:  "url",
				Value: match,
			})
		}
	}

	return deduplicateContacts(contacts)
}

// ExtractPricing finds pricing information in text
func ExtractPricing(text string) []PriceInfo {
	var prices []PriceInfo
	
	priceMatches := PricePattern.FindAllString(text, -1)
	durationMatches := DurationPattern.FindAllStringSubmatch(text, -1)

	// Try to pair durations with prices
	if len(priceMatches) > 0 && len(durationMatches) > 0 {
		for i := 0; i < len(priceMatches) && i < len(durationMatches); i++ {
			duration := durationMatches[i][1] + " " + durationMatches[i][2]
			price := strings.TrimSpace(priceMatches[i])
			
			prices = append(prices, PriceInfo{
				Duration: duration,
				Price:    price,
				Currency: extractCurrency(price),
			})
		}
	} else {
		// Just record prices without durations
		for _, price := range priceMatches {
			prices = append(prices, PriceInfo{
				Price:    strings.TrimSpace(price),
				Currency: extractCurrency(price),
			})
		}
	}

	return prices
}

// ExtractKeywords finds relevant service keywords in text
func ExtractKeywords(text string) []string {
	textLower := strings.ToLower(text)
	var found []string

	for _, keyword := range ServiceKeywords {
		if strings.Contains(textLower, strings.ToLower(keyword)) {
			found = append(found, keyword)
		}
	}

	return deduplicateStrings(found)
}

// ExtractCapabilities identifies mentioned capabilities/targets
func ExtractCapabilities(text string) []string {
	textLower := strings.ToLower(text)
	var found []string

	for _, target := range TargetKeywords {
		if strings.Contains(textLower, strings.ToLower(target)) {
			found = append(found, target)
		}
	}

	return deduplicateStrings(found)
}

// Helper functions

func extractCurrency(price string) string {
	priceLower := strings.ToLower(price)
	switch {
	case strings.Contains(priceLower, "btc"):
		return "BTC"
	case strings.Contains(priceLower, "eur"):
		return "EUR"
	case strings.Contains(priceLower, "$") || strings.Contains(priceLower, "usd"):
		return "USD"
	default:
		return "USD"
	}
}

func deduplicateContacts(contacts []Contact) []Contact {
	seen := make(map[string]bool)
	var result []Contact

	for _, contact := range contacts {
		key := contact.Type + ":" + contact.Value
		if !seen[key] {
			seen[key] = true
			result = append(result, contact)
		}
	}

	return result
}

func deduplicateStrings(items []string) []string {
	seen := make(map[string]bool)
	var result []string

	for _, item := range items {
		if !seen[item] {
			seen[item] = true
			result = append(result, item)
		}
	}

	return result
}
