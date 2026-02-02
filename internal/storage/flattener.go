package storage

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kyree/darkweb-intel-pipeline/internal/llmparser"
)

// FlattenFindings converts an LLMResponse to ThreatIntel rows
// Each finding becomes one row, linked to the parent segment
func FlattenFindings(response *llmparser.LLMResponse, segmentID uuid.UUID) []ThreatIntel {
	if response == nil || len(response.Findings) == 0 {
		return nil
	}

	intels := make([]ThreatIntel, 0, len(response.Findings))

	for _, finding := range response.Findings {
		intel := convertFindingToIntel(&finding, segmentID)
		intels = append(intels, intel)
	}

	return intels
}

// convertFindingToIntel converts a single ThreatFinding to ThreatIntel
func convertFindingToIntel(finding *llmparser.ThreatFinding, segmentID uuid.UUID) ThreatIntel {
	// Extract price value and currency
	priceValue, currency := ExtractPriceInfo(finding.Pricing)
	
	// If finding already has currency, use it
	if finding.Currency != "" {
		currency = finding.Currency
	}

	// Build combined text for classification
	combinedText := strings.Join([]string{
		finding.ThreadTitle,
		finding.Content,
		strings.Join(finding.Tags, " "),
	}, " ")

	// Classify offer type from tags and content
	offerType := ClassifyOfferType(finding.ThreatActor, combinedText, finding.Tags)

	// Determine target layer for DDoS services
	targetLayer := DetermineTargetLayer(combinedText, finding.Tags)

	// Determine confidence level
	confidenceLevel := ConfidenceLevelMedium  // Default from Phase 2

	// Determine threat level
	threatLevel := mapThreatLevel(finding.ThreatLevel)

	// Extract evidence snippet (first 200 chars of content)
	evidenceSnippet := finding.Content
	if len(evidenceSnippet) > 200 {
		evidenceSnippet = evidenceSnippet[:200] + "..."
	}

	intel := ThreatIntel{
		IntelID:             uuid.New(),
		SegmentID:           segmentID,
		ThreatActor:         finding.ThreatActor,
		ThreatGroup:         "",
		OfferType:           offerType,
		ThreatCategory:      inferCategory(offerType),
		TargetLayer:         targetLayer,
		PriceValue:          priceValue,
		Currency:            currency,
		ConfidenceScore:     0.6, // Medium default
		ConfidenceLevel:     confidenceLevel,
		ThreatLevel:         threatLevel,
		EvidenceSnippet:     evidenceSnippet,
		FullContent:         finding.Content,
		Contacts:            finding.Contacts,
		Tags:                finding.Tags,
		ValidationWarnings:  []string{},
		ExtractedAt:         time.Now(),
	}

	return intel
}

// ExtractPriceInfo extracts numerical price and currency from text
// Supports formats: $500, 0.5 BTC, €200, 50 XMR, 1.5 ETH, etc.
func ExtractPriceInfo(text string) (float32, string) {
	if text == "" {
		return 0, ""
	}

	textLower := strings.ToLower(text)
	
	// Check for "contact for price" or similar
	if strings.Contains(textLower, "contact") || strings.Contains(textLower, "pm") {
		return 0, ""
	}

	// Extract first number (with optional decimal)
	numberPattern := regexp.MustCompile(`(\d+[,\.]?\d*)`)
	matches := numberPattern.FindStringSubmatch(strings.ReplaceAll(text, ",", ""))
	
	var priceValue float32
	if len(matches) > 1 {
		if val, err := strconv.ParseFloat(matches[1], 32); err == nil {
			priceValue = float32(val)
		}
	}

	// Extract currency
	currencies := map[string]string{
		"$":    "USD",
		"usd":  "USD",
		"€":    "EUR",
		"eur":  "EUR",
		"£":    "GBP",
		"gbp":  "GBP",
		"₽":    "RUB",
		"rub":  "RUB",
		"руб":  "RUB",
		"btc":  "BTC",
		"bitcoin": "BTC",
		"eth":  "ETH",
		"ethereum": "ETH",
		"xmr":  "XMR",
		"monero": "XMR",
		"usdt": "USDT",
		"usdc": "USDC",
	}

	for symbol, code := range currencies {
		if strings.Contains(textLower, symbol) {
			return priceValue, code
		}
	}

	// Default to USD if we have a number but no currency
	if priceValue > 0 {
		return priceValue, "USD"
	}

	return 0, ""
}

// ClassifyOfferType determines the offer type from category, description, and tags
func ClassifyOfferType(category, description string, tags []string) OfferType {
	combinedText := strings.ToLower(category + " " + description + " " + strings.Join(tags, " "))

	// Check each offer type with multiple keywords
	offerPatterns := map[OfferType][]string{
		OfferTypeDDoS:        {"ddos", "denial of service", "dos attack", "botnet attack", "stress"},
		OfferTypeRansomware:  {"ransomware", "raas", "encrypt", "ransom", "locker"},
		OfferTypeMalware:     {"malware", "trojan", "rat", "remote access", "virus", "spyware"},
		OfferTypeBotnet:      {"botnet", "bot rental", "zombie", "c2", "command and control"},
		OfferTypeExploit:     {"exploit", "0day", "zero-day", "vulnerability", "rce", "code execution"},
		OfferTypeDatabase:    {"database", "dump", "leak", "sql", "records"},
		OfferTypeCredentials: {"credentials", "creds", "accounts", "login", "password", "combo"},
		OfferTypePhishing:    {"phishing", "phish kit", "landing page", "email template"},
		OfferTypeCryptojacking: {"cryptojacking", "miner", "mining", "crypto mining"},
		OfferTypeLoader:      {"loader", "stub", "crypter", "fud", "fully undetectable"},
		OfferTypeAccessBroker: {"access", "rdp", "vpn", "shell", "ssh", "initial access"},
		OfferTypeCarding:     {"carding", "cc", "credit card", "card dump", "cvv"},
		OfferTypeDropService: {"drop", "money mule", "cashout", "transfer"},
		OfferTypeDataBreach:  {"breach", "data breach", "stolen data", "hacked"},
		OfferTypeAPT:         {"apt", "advanced persistent", "nation state"},
		OfferTypeInsider:     {"insider", "employee", "internal access"},
		OfferTypeCryptocurrency: {"crypto", "bitcoin", "ethereum", "wallet", "exchange"},
		OfferTypeVPN:         {"vpn", "proxy", "socks", "anonymity"},
		OfferTypeTutorial:    {"tutorial", "guide", "how to", "course", "training"},
	}

	for offerType, patterns := range offerPatterns {
		for _, pattern := range patterns {
			if strings.Contains(combinedText, pattern) {
				return offerType
			}
		}
	}

	return OfferTypeOther
}

// DetermineTargetLayer detects if attack is Layer 4, Layer 7, or both
func DetermineTargetLayer(description string, tags []string) TargetLayer {
	combinedText := strings.ToLower(description + " " + strings.Join(tags, " "))

	hasL4 := strings.Contains(combinedText, "layer 4") || 
	         strings.Contains(combinedText, "layer4") ||
	         strings.Contains(combinedText, "l4") ||
	         strings.Contains(combinedText, "udp") ||
	         strings.Contains(combinedText, "syn flood") ||
	         strings.Contains(combinedText, "icmp")

	hasL7 := strings.Contains(combinedText, "layer 7") || 
	         strings.Contains(combinedText, "layer7") ||
	         strings.Contains(combinedText, "l7") ||
	         strings.Contains(combinedText, "http") ||
	         strings.Contains(combinedText, "application") ||
	         strings.Contains(combinedText, "slowloris")

	if hasL4 && hasL7 {
		return TargetLayerMixed
	} else if hasL7 {
		return TargetLayerL7
	} else if hasL4 {
		return TargetLayerL4
	}

	return "" // Not an attack or layer not specified
}

// mapThreatLevel converts string threat level to enum
func mapThreatLevel(level string) ThreatLevel {
	switch strings.ToLower(level) {
	case "critical":
		return ThreatLevelCritical
	case "high":
		return ThreatLevelHigh
	case "medium":
		return ThreatLevelMedium
	case "low":
		return ThreatLevelLow
	default:
		return ThreatLevelMedium
	}
}

// inferCategory infers threat category from offer type
func inferCategory(offerType OfferType) string {
	categoryMap := map[OfferType]string{
		OfferTypeDDoS:          "DDoS Services",
		OfferTypeRansomware:    "Ransomware",
		OfferTypeMalware:       "Malware",
		OfferTypeBotnet:        "Botnet Services",
		OfferTypeExploit:       "Exploits",
		OfferTypeDatabase:      "Data Leaks",
		OfferTypeCredentials:   "Stolen Credentials",
		OfferTypePhishing:      "Phishing",
		OfferTypeCryptojacking: "Cryptojacking",
		OfferTypeLoader:        "Malware Loaders",
		OfferTypeAccessBroker:  "Access Brokering",
		OfferTypeCarding:       "Carding",
		OfferTypeDropService:   "Money Services",
		OfferTypeDataBreach:    "Data Breaches",
		OfferTypeAPT:           "APT",
		OfferTypeInsider:       "Insider Threats",
		OfferTypeCryptocurrency: "Cryptocurrency",
		OfferTypeVPN:           "Anonymity Services",
		OfferTypeTutorial:      "Tutorials",
		OfferTypeOther:         "Other",
	}

	if category, ok := categoryMap[offerType]; ok {
		return category
	}
	return "Unknown"
}
