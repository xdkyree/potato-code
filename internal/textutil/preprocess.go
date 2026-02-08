package textutil

import (
	"regexp"
	"strings"
)

var (
	// Regex patterns for content that should be removed before LLM processing
	base64ImagePattern   = regexp.MustCompile(`data:image/[^;]+;[^,]+,[\w+/=]+`)
	markdownImagePattern = regexp.MustCompile(`!\[[^\]]*\]\([^)]+\)`)
	htmlImagePattern     = regexp.MustCompile(`<img[^>]*>`)
	excessiveWhitespace  = regexp.MustCompile(`\n{3,}`)
	base64BlockPattern   = regexp.MustCompile(`[A-Za-z0-9+/]{100,}={0,2}`) // Long base64 strings
)

// CleanContentForLLM removes noise and non-semantic content before LLM processing
// This includes:
// - Base64 encoded images
// - Markdown/HTML image tags
// - Long base64 blocks
// - Excessive whitespace
func CleanContentForLLM(text string) string {
	// Remove base64 encoded images (data:image/...)
	text = base64ImagePattern.ReplaceAllString(text, "[IMAGE_REMOVED]")

	// Remove markdown images
	text = markdownImagePattern.ReplaceAllString(text, "[IMAGE]")

	// Remove HTML images
	text = htmlImagePattern.ReplaceAllString(text, "[IMAGE]")

	// Remove standalone long base64 blocks (likely embedded resources)
	text = base64BlockPattern.ReplaceAllStringFunc(text, func(match string) string {
		// Only remove if it's actually long base64 (not legitimate text)
		if len(match) > 200 && isLikelyBase64(match) {
			return "[BINARY_DATA_REMOVED]"
		}
		return match
	})

	// Collapse excessive newlines (more than 2 in a row)
	text = excessiveWhitespace.ReplaceAllString(text, "\n\n")

	return text
}

// isLikelyBase64 checks if a string looks like base64 data
func isLikelyBase64(s string) bool {
	if len(s) < 50 {
		return false
	}

	// Count alphanumeric vs other chars
	base64Chars := 0
	for _, c := range s {
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') || c == '+' || c == '/' || c == '=' {
			base64Chars++
		}
	}

	// If >95% of chars are base64-compatible, it's likely base64
	ratio := float64(base64Chars) / float64(len(s))
	return ratio > 0.95
}

// FindKeywordLocationsWithBoundaries finds keyword locations using word boundaries
// This prevents matching "ddos" inside "abcddosxyz" or base64 strings
func FindKeywordLocationsWithBoundaries(text string, keywords []string) []int {
	locations := make([]int, 0)
	textLower := strings.ToLower(text)

	for _, keyword := range keywords {
		keywordLower := strings.ToLower(keyword)
		index := 0

		for {
			pos := strings.Index(textLower[index:], keywordLower)
			if pos == -1 {
				break
			}

			actualPos := index + pos

			// Check word boundaries
			isWordStart := actualPos == 0 || !isWordCharRune(rune(textLower[actualPos-1]))
			isWordEnd := actualPos+len(keywordLower) >= len(textLower) ||
				!isWordCharRune(rune(textLower[actualPos+len(keywordLower)]))

			if isWordStart && isWordEnd {
				locations = append(locations, actualPos)
			}

			index = actualPos + len(keywordLower)
		}
	}

	return locations
}

// isWordCharRune checks if a rune is alphanumeric or underscore (word char)
// Hyphens are NOT word chars, so they act as boundaries
func isWordCharRune(r rune) bool {
	return (r >= 'a' && r <= 'z') ||
		(r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9') ||
		r == '_'
}
