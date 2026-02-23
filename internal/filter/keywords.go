package filter

import (
	"strings"
	"sync"

	goahocorasick "github.com/anknown/ahocorasick"
)

// KeywordMatcher uses Aho-Corasick algorithm for efficient O(n) keyword matching.
type KeywordMatcher struct {
	machine *goahocorasick.Machine
	mu      sync.RWMutex
	count   int // number of unique keywords loaded
}

// NewKeywordMatcher creates a new keyword matcher.
func NewKeywordMatcher() *KeywordMatcher {
	return &KeywordMatcher{}
}

// Initialize builds the Aho-Corasick automaton from critical and dynamic keywords.
// This should be called before any matching operations.
func (k *KeywordMatcher) Initialize(criticalKeywords, dynamicKeywords []string) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	// Combine and normalize all keywords
	var allKeywords []string
	keywordSet := make(map[string]bool) // Deduplication

	// Add critical keywords
	for _, kw := range criticalKeywords {
		normalized := strings.ToLower(strings.TrimSpace(kw))
		if normalized != "" && !keywordSet[normalized] {
			allKeywords = append(allKeywords, normalized)
			keywordSet[normalized] = true
		}
	}

	// Add dynamic keywords
	for _, kw := range dynamicKeywords {
		normalized := strings.ToLower(strings.TrimSpace(kw))
		if normalized != "" && !keywordSet[normalized] {
			allKeywords = append(allKeywords, normalized)
			keywordSet[normalized] = true
		}
	}

	// Build Aho-Corasick machine
	m := new(goahocorasick.Machine)
	
	// Handle empty keyword list
	if len(allKeywords) == 0 {
		k.machine = nil
		k.count = 0
		return nil
	}
	
	// Convert strings to [][]rune as required by the library
	var runeKeywords [][]rune
	for _, kw := range allKeywords {
		runeKeywords = append(runeKeywords, []rune(kw))
	}
	
	if err := m.Build(runeKeywords); err != nil {
		return err
	}

	k.machine = m
	k.count = len(allKeywords)
	return nil
}

// KeywordCount returns the number of unique keywords loaded into the matcher.
func (k *KeywordMatcher) KeywordCount() int {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.count
}

// HasMatch performs O(n) text scanning for any of the loaded keywords.
// Returns true if at least one keyword is found.
func (k *KeywordMatcher) HasMatch(text string) bool {
	k.mu.RLock()
	defer k.mu.RUnlock()

	if k.machine == nil {
		return false // No keywords loaded
	}

	// Normalize text for case-insensitive matching
	normalized := strings.ToLower(text)

	// Use Aho-Corasick to find matches
	terms := k.machine.MultiPatternSearch([]rune(normalized), false)

	return len(terms) > 0
}

// GetMatches returns all matched keywords in the text.
// Useful for debugging and logging.
func (k *KeywordMatcher) GetMatches(text string) []string {
	k.mu.RLock()
	defer k.mu.RUnlock()

	if k.machine == nil {
		return nil
	}

	normalized := strings.ToLower(text)
	terms := k.machine.MultiPatternSearch([]rune(normalized), false)

	var matches []string
	seen := make(map[string]bool)

	for _, term := range terms {
		keyword := string(term.Word)
		if !seen[keyword] {
			matches = append(matches, keyword)
			seen[keyword] = true
		}
	}

	return matches
}
