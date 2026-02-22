package filter

import (
	"bufio"
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"sync"
)

// HazmatFilter blocks content containing extreme NSFW/toxicity terms.
type HazmatFilter struct {
	terms map[string]*regexp.Regexp // term → compiled word-boundary pattern
	mu    sync.RWMutex
}

// NewHazmatFilter creates a new hazmat filter.
func NewHazmatFilter() *HazmatFilter {
	return &HazmatFilter{
		terms: make(map[string]*regexp.Regexp),
	}
}

// LoadTermsFromFile loads hazmat terms from a file using the provided FileLoader.
// The file should contain one term per line. Empty lines and lines starting with # are ignored.
func (h *HazmatFilter) LoadTermsFromFile(path string, loader FileLoader) error {
	data, err := loader.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read hazmat terms file: %w", err)
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		normalized := strings.ToLower(line)
		h.terms[normalized] = regexp.MustCompile(`\b` + regexp.QuoteMeta(normalized) + `\b`)
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("error scanning hazmat terms: %w", err)
	}
	return nil
}

// ContainsHazmatTerm checks if the text contains any hazmat terms.
// Uses whole-word matching to avoid false positives.
// Returns (found, matchedTerm) where found=true if a hazmat term was detected.
func (h *HazmatFilter) ContainsHazmatTerm(text string) (bool, string) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	normalized := strings.ToLower(text)
	for term, pattern := range h.terms {
		if pattern.MatchString(normalized) {
			return true, term
		}
	}
	return false, ""
}

// TermCount returns the number of loaded hazmat terms.
func (h *HazmatFilter) TermCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.terms)
}
