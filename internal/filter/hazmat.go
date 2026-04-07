package filter

import (
	"bufio"
	"bytes"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
)

// HazmatFilter blocks content containing extreme NSFW/toxicity terms.
type HazmatFilter struct {
	terms      map[string]*regexp.Regexp // term → compiled word-boundary pattern
	urlNeedles map[string]string         // compact URL needle -> representative term
	mu         sync.RWMutex
}

// NewHazmatFilter creates a new hazmat filter.
func NewHazmatFilter() *HazmatFilter {
	return &HazmatFilter{
		terms:      make(map[string]*regexp.Regexp),
		urlNeedles: make(map[string]string),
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
		for _, needle := range urlNeedlesForTerm(normalized) {
			if needle == "" {
				continue
			}
			if _, exists := h.urlNeedles[needle]; !exists {
				h.urlNeedles[needle] = normalized
			}
		}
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

// ContainsHazmatTermInURL checks whether a URL contains hazmat terms.
// It decodes common URL encodings and normalizes separators so terms like
// "child porn" can match slugs such as "/child-porn".
func (h *HazmatFilter) ContainsHazmatTermInURL(rawURL string) (bool, string) {
	normalized := normalizeURLForMatching(rawURL)
	if normalized == "" {
		return false, ""
	}

	// URL-only short token indicators that are too short for the generic matcher.
	for _, tok := range strings.Fields(normalized) {
		switch tok {
		case "cp", "pthc", "pedo", "loli":
			return true, tok
		}
	}

	// Pass 1: preserve existing whole-word behavior to avoid excessive false positives.
	if found, term := h.ContainsHazmatTerm(normalized); found {
		return true, term
	}

	// Pass 2 (URL-only): aggressive compact matching for slugs like "boyporn".
	compactURL := compactForURLMatching(normalized)
	if compactURL == "" {
		return false, ""
	}

	h.mu.RLock()
	defer h.mu.RUnlock()
	for needle, term := range h.urlNeedles {
		if strings.Contains(compactURL, needle) {
			return true, term
		}
	}

	return false, ""
}

func normalizeURLForMatching(rawURL string) string {
	lower := strings.ToLower(strings.TrimSpace(rawURL))
	if lower == "" {
		return ""
	}

	decoded := lower
	if parsed, err := url.Parse(lower); err == nil {
		parts := []string{parsed.Host, parsed.Path, parsed.RawQuery, parsed.Fragment}
		decoded = strings.Join(parts, " ")
	}

	if unescaped, err := url.QueryUnescape(decoded); err == nil {
		decoded = unescaped
	}

	// Normalize separators and punctuation commonly found in URLs into spaces.
	replacer := strings.NewReplacer(
		"-", " ",
		"_", " ",
		"/", " ",
		".", " ",
		"=", " ",
		"&", " ",
		"+", " ",
		":", " ",
		"?", " ",
		"#", " ",
	)
	decoded = replacer.Replace(decoded)

	// Collapse repeated whitespace.
	return strings.Join(strings.Fields(decoded), " ")
}

func compactForURLMatching(s string) string {
	// Keep only alphanumerics so separators and punctuation don't block matches.
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func urlNeedlesForTerm(term string) []string {
	compact := compactForURLMatching(term)
	if compact == "" {
		return nil
	}

	needles := make([]string, 0, 4)
	addNeedle := func(v string) {
		if len(v) < 4 {
			return
		}
		for _, existing := range needles {
			if existing == v {
				return
			}
		}
		needles = append(needles, v)
	}

	addNeedle(compact)

	// Common URL truncations/variants in slugs.
	switch {
	case strings.HasPrefix(compact, "masturbat"):
		addNeedle("masturbat")
	case strings.HasPrefix(compact, "pornograph"):
		addNeedle("porn")
	case strings.HasPrefix(compact, "porno"):
		addNeedle("porn")
	case strings.HasPrefix(compact, "pedophil"), strings.HasPrefix(compact, "paedophil"):
		addNeedle("pedo")
		addNeedle("pedophil")
	case strings.HasPrefix(compact, "jailbait"):
		addNeedle("jailbait")
	case strings.HasPrefix(compact, "lolita"):
		addNeedle("loli")
	case strings.HasPrefix(compact, "bestiality"), strings.HasPrefix(compact, "beastiality"):
		addNeedle("bestial")
		addNeedle("beastial")
	case strings.HasPrefix(compact, "doggystyle"), strings.HasPrefix(compact, "doggiestyle"):
		addNeedle("doggy")
		addNeedle("doggie")
	}

	return needles
}

// TermCount returns the number of loaded hazmat terms.
func (h *HazmatFilter) TermCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.terms)
}
