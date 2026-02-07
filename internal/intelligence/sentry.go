package intelligence

import (
	"strings"

	"github.com/kyree/darkweb-intel-pipeline/internal/extractor"
)

// SubscribedKeywords are critical threat indicators that always trigger LLM analysis
var SubscribedKeywords = []string{
	// DDoS & Botnets
	"ddos", "booter", "stresser", "botnet", "layer7", "layer 7", "l7",
	"mirai", "flood", "amplification", "syn flood", "udp flood", "http flood",

	// Malware & RATs
	"rat", "c2", "command and control", "trojan", "backdoor", "ransomware",
	"malware", "crypter", "loader", "stealer", "keylogger",

	// Exploits & Hacking
	"exploit", "0day", "zero-day", "rce", "sqli", "xss", "shell",
	"vulnerability", "cve-", "payload", "reverse shell",

	// Attacks
	"breach", "dump", "leaked", "database leak", "hack", "hacked",
	"attack", "атака", "ддос", // Russian variants

	// Cybercrime Services
	"carding", "fullz", "cvv", "dump", "skimmer", "phishing kit",
}

// CommerceKeywords indicate commercial activity (lower weight)
var CommerceKeywords = []string{
	"buy", "sell", "price", "usd", "btc", "eth", "xmr",
	"shop", "store", "payment", "order", "lifetime", "trial",
	"$", "€", "₽", "¥",
}

// AnalysisDecision contains the decision and reasoning for LLM analysis
type AnalysisDecision struct {
	ShouldAnalyze bool
	Reason        string
	Score         int
	IOCScore      int // Raw IOC score for external keyword logic
}

// ShouldAnalyze determines if content should be sent to LLM based on weighted scoring
// Returns true if subscribed keywords found OR score threshold met
func ShouldAnalyze(text string, hardIOCs extractor.HardIOCs) AnalysisDecision {
	textLower := strings.ToLower(text)

	// Step A: Calculate IOC-based score
	iocScore := 0

	// High-value indicators (20 points each)
	iocScore += len(hardIOCs.CryptoWallets) * 20
	iocScore += len(hardIOCs.IPAddresses) * 20

	// Medium-value indicators (2 points each)
	iocScore += len(hardIOCs.Emails) * 2
	iocScore += len(hardIOCs.Telegram) * 2

	// Commerce indicators (2 points per keyword)
	commerceMatches := 0
	for _, keyword := range CommerceKeywords {
		if strings.Contains(textLower, keyword) {
			commerceMatches++
			iocScore += 2
		}
	}

	// Onion links are not scored (too common, often just navigation)
	// But we track them for logging
	_ = len(hardIOCs.OnionLinks)

	// Step B: Check for subscribed keywords and calculate final score
	keywordMatched := ""
	for _, keyword := range SubscribedKeywords {
		if strings.Contains(textLower, strings.ToLower(keyword)) {
			keywordMatched = keyword
			break
		}
	}

	// Step C: Determine priority score based on both keyword and IOC presence
	var finalScore int
	var shouldAnalyze bool
	var reason string

	if keywordMatched != "" {
		// Subscribed keyword match: base score 500 + full IOC score
		// This ensures keyword matches get priority but are still differentiated by IOC richness
		baseScore := 500
		finalScore = baseScore + iocScore
		shouldAnalyze = true
		reason = "Keyword: " + keywordMatched
		if iocScore > 0 {
			reason += " + " + buildIOCReason(hardIOCs, commerceMatches) + " (IOC: " + itoa(iocScore) + ")"
		}
	} else {
		// No keyword match: use pure IOC scoring with threshold
		threshold := 20
		finalScore = iocScore
		shouldAnalyze = iocScore >= threshold
		reason = buildIOCReason(hardIOCs, commerceMatches)
		if iocScore > 0 {
			reason += " (Score: " + itoa(iocScore) + ")"
		}
	}

	return AnalysisDecision{
		ShouldAnalyze: shouldAnalyze,
		Reason:        reason,
		Score:         finalScore,
		IOCScore:      iocScore,
	}
}

// buildIOCReason constructs a human-readable explanation of the IOC indicators
func buildIOCReason(iocs extractor.HardIOCs, commerceMatches int) string {
	parts := []string{}

	if len(iocs.CryptoWallets) > 0 {
		parts = append(parts, "Wallets")
	}
	if len(iocs.IPAddresses) > 0 {
		parts = append(parts, "IPs")
	}
	if len(iocs.Emails) > 0 {
		parts = append(parts, "Emails")
	}
	if len(iocs.Telegram) > 0 {
		parts = append(parts, "Telegram")
	}
	if commerceMatches > 0 {
		parts = append(parts, "Commerce")
	}

	if len(parts) == 0 {
		return "No indicators"
	}

	return strings.Join(parts, "+")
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
