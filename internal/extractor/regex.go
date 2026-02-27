package extractor

import (
	"regexp"
	"strings"
)

// HardIOCs represents hard indicators of compromise extracted via regex
type HardIOCs struct {
	CryptoWallets []CryptoWallet `json:"crypto_wallets,omitempty"`
	Emails        []string       `json:"emails,omitempty"`
	OnionLinks    []string       `json:"onion_links,omitempty"`
	Telegram      []string       `json:"telegram,omitempty"`
	IPAddresses   []string       `json:"ip_addresses,omitempty"`
}

// CryptoWallet represents a cryptocurrency wallet address
type CryptoWallet struct {
	Type    string `json:"type"`    // "BTC", "XMR", "ETH", etc.
	Address string `json:"address"` // The wallet address
}

// Optimized regex patterns for hard indicators
var (
	// Bitcoin addresses (P2PKH, P2SH, Bech32)
	btcP2PKHPattern  = regexp.MustCompile(`\b[13][a-km-zA-HJ-NP-Z1-9]{25,34}\b`)
	btcBech32Pattern = regexp.MustCompile(`\bbc1[a-z0-9]{39,87}\b`)

	// Monero addresses (95 or 106 characters starting with 4 or 8)
	xmrPattern = regexp.MustCompile(`\b[48][0-9AB][1-9A-HJ-NP-Za-km-z]{93,104}\b`)

	// Ethereum addresses (0x followed by 40 hex chars)
	ethPattern = regexp.MustCompile(`\b0x[a-fA-F0-9]{40}\b`)

	// Email pattern (more precise than existing)
	emailPatternStrict = regexp.MustCompile(`\b[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}\b`)

	// Onion v3 addresses (56 chars) and v2 (16 chars)
	onionV3Pattern = regexp.MustCompile(`\b[a-z2-7]{56}\.onion\b`)
	onionV2Pattern = regexp.MustCompile(`\b[a-z2-7]{16}\.onion\b`)

	// Telegram handles (@username)
	// Rules: must start with a letter, only [a-zA-Z0-9_] allowed (no dots/hyphens/plus),
	// total length 5–32. We also strip emails before matching and apply a blacklist.
	telegramPatternStrict = regexp.MustCompile(`@[a-zA-Z][a-zA-Z0-9_]{4,31}\b`)
)

// telegramBlacklist contains lowercase names that are email domains / providers,
// not Telegram handles. Extend as needed.
var telegramBlacklist = map[string]bool{
	"@gmail":      true,
	"@yahoo":      true,
	"@hotmail":    true,
	"@outlook":    true,
	"@proton":     true,
	"@protonmail": true,
	"@tutanota":   true,
	"@yandex":     true,
	"@mail2tor":   true,
	"@tormail":    true,
	"@onionmail":  true,
	"@keemail":    true,
	"@email":      true,
	"@example":    true,
	"@icloud":     true,
	"@fastmail":   true,
	"@riseup":     true,
	"@disroot":    true,
	"@guerrilla":  true,
	"@cock":       true,
	"@airmail":    true,
	"@mailfence":  true,
	"@posteo":     true,
	"@zohomail":   true,
	"@skiff":      true,
}

var (
	// IPv4 addresses (with port optional)
	ipv4Pattern = regexp.MustCompile(`\b(?:(?:25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.){3}(?:25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)(?::[0-9]{1,5})?\b`)
)

// ExtractHardIndicators extracts all hard IOCs from text using optimized regex
func ExtractHardIndicators(text string) HardIOCs {
	iocs := HardIOCs{
		CryptoWallets: make([]CryptoWallet, 0),
		Emails:        make([]string, 0),
		OnionLinks:    make([]string, 0),
		Telegram:      make([]string, 0),
		IPAddresses:   make([]string, 0),
	}

	// Track seen items for deduplication
	seenWallets := make(map[string]bool)
	seenEmails := make(map[string]bool)
	seenOnions := make(map[string]bool)
	seenTelegram := make(map[string]bool)
	seenIPs := make(map[string]bool)

	// Extract Bitcoin addresses
	for _, match := range btcP2PKHPattern.FindAllString(text, -1) {
		if !seenWallets[match] && isValidBTC(match) {
			seenWallets[match] = true
			iocs.CryptoWallets = append(iocs.CryptoWallets, CryptoWallet{
				Type:    "BTC",
				Address: match,
			})
		}
	}

	for _, match := range btcBech32Pattern.FindAllString(text, -1) {
		if !seenWallets[match] {
			seenWallets[match] = true
			iocs.CryptoWallets = append(iocs.CryptoWallets, CryptoWallet{
				Type:    "BTC",
				Address: match,
			})
		}
	}

	// Extract Monero addresses
	for _, match := range xmrPattern.FindAllString(text, -1) {
		if !seenWallets[match] {
			seenWallets[match] = true
			iocs.CryptoWallets = append(iocs.CryptoWallets, CryptoWallet{
				Type:    "XMR",
				Address: match,
			})
		}
	}

	// Extract Ethereum addresses
	for _, match := range ethPattern.FindAllString(text, -1) {
		if !seenWallets[match] {
			seenWallets[match] = true
			iocs.CryptoWallets = append(iocs.CryptoWallets, CryptoWallet{
				Type:    "ETH",
				Address: match,
			})
		}
	}

	// Extract emails
	for _, match := range emailPatternStrict.FindAllString(text, -1) {
		normalized := strings.ToLower(match)
		if !seenEmails[normalized] && !isBlacklistedEmail(normalized) {
			seenEmails[normalized] = true
			iocs.Emails = append(iocs.Emails, match)
		}
	}

	// Extract onion links
	for _, match := range onionV3Pattern.FindAllString(text, -1) {
		if !seenOnions[match] {
			seenOnions[match] = true
			iocs.OnionLinks = append(iocs.OnionLinks, match)
		}
	}

	for _, match := range onionV2Pattern.FindAllString(text, -1) {
		if !seenOnions[match] {
			seenOnions[match] = true
			iocs.OnionLinks = append(iocs.OnionLinks, match)
		}
	}

	// Extract Telegram handles.
	// Strip email addresses first so that the domain part of "user@gmail.com"
	// is never mistaken for a Telegram handle.
	telegramText := emailPatternStrict.ReplaceAllString(text, " ")
	for _, match := range telegramPatternStrict.FindAllString(telegramText, -1) {
		normalized := strings.ToLower(match)
		// Skip well-known email provider names and other blacklisted tokens.
		if telegramBlacklist[normalized] {
			continue
		}
		if !seenTelegram[normalized] {
			seenTelegram[normalized] = true
			iocs.Telegram = append(iocs.Telegram, match)
		}
	}

	// Extract IP addresses
	for _, match := range ipv4Pattern.FindAllString(text, -1) {
		if !seenIPs[match] && !isPrivateIP(match) {
			seenIPs[match] = true
			iocs.IPAddresses = append(iocs.IPAddresses, match)
		}
	}

	return iocs
}

// isValidBTC performs basic validation on Bitcoin addresses
func isValidBTC(addr string) bool {
	// Basic length checks
	if len(addr) < 26 || len(addr) > 35 {
		return false
	}

	// Must start with 1 or 3
	if addr[0] != '1' && addr[0] != '3' {
		return false
	}

	// Avoid common false positives (sequences of same character)
	if strings.Count(addr, string(addr[0])) > len(addr)/2 {
		return false
	}

	return true
}

// isBlacklistedEmail filters out common false positives
func isBlacklistedEmail(email string) bool {
	blacklist := []string{
		"example.com",
		"test.com",
		"localhost",
		"domain.com",
	}

	for _, domain := range blacklist {
		if strings.HasSuffix(email, "@"+domain) {
			return true
		}
	}

	return false
}

// isPrivateIP filters out private IP ranges
func isPrivateIP(ip string) bool {
	// Remove port if present
	if idx := strings.Index(ip, ":"); idx != -1 {
		ip = ip[:idx]
	}

	// Check for private ranges
	privateRanges := []string{
		"10.",
		"192.168.",
		"172.16.", "172.17.", "172.18.", "172.19.",
		"172.20.", "172.21.", "172.22.", "172.23.",
		"172.24.", "172.25.", "172.26.", "172.27.",
		"172.28.", "172.29.", "172.30.", "172.31.",
		"127.",
		"0.",
		"169.254.",
	}

	for _, prefix := range privateRanges {
		if strings.HasPrefix(ip, prefix) {
			return true
		}
	}

	return false
}

// HasAnyIndicators returns true if any hard indicators were found
func (h *HardIOCs) HasAnyIndicators() bool {
	return len(h.CryptoWallets) > 0 ||
		len(h.Emails) > 0 ||
		len(h.OnionLinks) > 0 ||
		len(h.Telegram) > 0 ||
		len(h.IPAddresses) > 0
}

// Count returns the total number of indicators found
func (h *HardIOCs) Count() int {
	return len(h.CryptoWallets) +
		len(h.Emails) +
		len(h.OnionLinks) +
		len(h.Telegram) +
		len(h.IPAddresses)
}
