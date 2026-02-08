package intelligence

import (
	"strings"

	"github.com/kyree/darkweb-intel-pipeline/internal/extractor"
)

// ScoringRule defines a category of keywords with their scoring parameters
type ScoringRule struct {
	Name     string   // Category name for logging
	Keywords []string // Keywords to match
	Weight   int      // Points per occurrence
	MaxScore int      // Maximum points this category can contribute
}

// ScoringRules defines all keyword-based scoring categories
var ScoringRules = []ScoringRule{
	{
		Name:     "Critical Threat",
		Weight:   50,
		MaxScore: 200,
		Keywords: []string{
			"ransomware", "c2", "command and control", "exploit", "0day", "zero-day", "backdoor",
			"rat", "trojan", "malware", "crypter", "loader", "stealer", "keylogger",
			"vulnerability", "cve-", "payload", "reverse shell", "rce", "sqli", "xss", "shell",
		},
	},
	{
		Name:     "High Interest",
		Weight:   20,
		MaxScore: 100,
		Keywords: []string{
			"leak", "leaked", "database leak", "database", "ddos", "botnet", "hack", "hacked",
			"breach", "dump", "booter", "stresser", "mirai", "flood", "amplification",
			"syn flood", "udp flood", "http flood", "layer7", "layer 7", "l7",
			"attack", "атака", "ддос", // Russian variants
			"carding", "fullz", "cvv", "skimmer", "phishing kit",
		},
	},
	{
		Name:     "Commerce",
		Weight:   1,
		MaxScore: 10,
		Keywords: []string{
			"buy", "sell", "price", "usd",
			"btc", "eth", "xmr", "shop", "store", "payment", "order", "lifetime", "trial",
			"$", "€", "₽", "¥",
		},
	},
}

// AnalysisDecision contains the decision and reasoning for LLM analysis
type AnalysisDecision struct {
	ShouldAnalyze bool
	Reason        string
	Score         int
	IOCScore      int // Raw IOC score for external keyword logic

	// Individual category scores for database storage
	CriticalThreatScore int
	HighInterestScore   int
	CommerceScore       int

	// Keyword matching details for analytics
	MatchedKeywords    []string
	KeywordOccurrences map[string]uint32

	CategoryScores map[string]int // Breakdown by category
}

// ShouldAnalyze determines if content should be sent to LLM based on density-weighted scoring
// Uses granular scoring rules with per-category caps and occurrence counting
func ShouldAnalyze(text string, hardIOCs extractor.HardIOCs) AnalysisDecision {
	textLower := strings.ToLower(text)

	// Step 1: Calculate density-based keyword scores
	categoryScores := make(map[string]int)
	totalKeywordScore := 0
	matchedCategories := []string{}

	// Track matched keywords and their occurrences for database analytics
	keywordOccurrences := make(map[string]uint32)
	matchedKeywordSet := make(map[string]bool)

	// Individual category scores for database storage
	var criticalThreatScore, highInterestScore, commerceScore int

	for _, rule := range ScoringRules {
		occurrences := 0

		// Count all occurrences of keywords in this category
		for _, keyword := range rule.Keywords {
			count := countOccurrences(textLower, strings.ToLower(keyword))
			if count > 0 {
				occurrences += count
				keywordOccurrences[keyword] = uint32(count)
				matchedKeywordSet[keyword] = true
			}
		}

		if occurrences > 0 {
			// Calculate score: occurrences * weight, capped at MaxScore
			categoryScore := occurrences * rule.Weight
			if categoryScore > rule.MaxScore {
				categoryScore = rule.MaxScore
			}

			categoryScores[rule.Name] = categoryScore
			totalKeywordScore += categoryScore
			matchedCategories = append(matchedCategories, rule.Name)

			// Store in individual fields for database
			switch rule.Name {
			case "Critical Threat":
				criticalThreatScore = categoryScore
			case "High Interest":
				highInterestScore = categoryScore
			case "Commerce":
				commerceScore = categoryScore
			}
		}
	}

	// Convert matched keywords set to sorted slice
	matchedKeywords := make([]string, 0, len(matchedKeywordSet))
	for keyword := range matchedKeywordSet {
		matchedKeywords = append(matchedKeywords, keyword)
	}

	// Step 2: Calculate IOC-based score (no caps)
	iocScore := 0
	iocComponents := []string{}

	// High-value indicators (30 points each, no cap)
	if len(hardIOCs.CryptoWallets) > 0 {
		walletScore := len(hardIOCs.CryptoWallets) * 30
		iocScore += walletScore
		categoryScores["Crypto Wallets"] = walletScore
		iocComponents = append(iocComponents, "Wallets")
	}

	if len(hardIOCs.IPAddresses) > 0 {
		ipScore := len(hardIOCs.IPAddresses) * 30
		iocScore += ipScore
		categoryScores["IP Addresses"] = ipScore
		iocComponents = append(iocComponents, "IPs")
	}

	// Onion links explicitly excluded (0 points as per requirements)
	// Emails and Telegram also excluded from new scoring system

	// Step 3: Calculate total score
	totalScore := totalKeywordScore + iocScore

	// Step 4: Apply threshold and make decision
	const threshold = 50
	shouldAnalyze := totalScore >= threshold

	// Step 5: Build human-readable reason
	reason := buildScoringReason(matchedCategories, iocComponents, categoryScores, totalScore)

	return AnalysisDecision{
		ShouldAnalyze:       shouldAnalyze,
		Reason:              reason,
		Score:               totalScore,
		IOCScore:            iocScore,
		CriticalThreatScore: criticalThreatScore,
		HighInterestScore:   highInterestScore,
		CommerceScore:       commerceScore,
		MatchedKeywords:     matchedKeywords,
		KeywordOccurrences:  keywordOccurrences,
		CategoryScores:      categoryScores,
	}
}

// countOccurrences counts how many times a substring appears in text
func countOccurrences(text, substring string) int {
	if len(substring) == 0 {
		return 0
	}

	count := 0
	index := 0

	for {
		pos := strings.Index(text[index:], substring)
		if pos == -1 {
			break
		}
		count++
		index += pos + len(substring)
	}

	return count
}

// buildScoringReason constructs a human-readable explanation of the scoring decision
func buildScoringReason(categories []string, iocs []string, scores map[string]int, total int) string {
	if total == 0 {
		return "No indicators (Score: 0)"
	}

	parts := []string{}

	// Add keyword categories
	for _, cat := range categories {
		if score, exists := scores[cat]; exists && score > 0 {
			parts = append(parts, cat+"("+itoa(score)+")")
		}
	}

	// Add IOC components
	for _, ioc := range iocs {
		var scoreName string
		if ioc == "Wallets" {
			scoreName = "Crypto Wallets"
		} else if ioc == "IPs" {
			scoreName = "IP Addresses"
		}

		if score, exists := scores[scoreName]; exists && score > 0 {
			parts = append(parts, ioc+"("+itoa(score)+")")
		}
	}

	if len(parts) == 0 {
		return "Score: " + itoa(total)
	}

	return strings.Join(parts, " + ") + " = " + itoa(total)
}

// itoa is a simple integer to string conversion
func itoa(n int) string {
	if n == 0 {
		return "0"
	}

	negative := n < 0
	if negative {
		n = -n
	}

	var result []byte
	for n > 0 {
		result = append([]byte{byte('0' + n%10)}, result...)
		n /= 10
	}

	if negative {
		result = append([]byte{'-'}, result...)
	}

	return string(result)
}
