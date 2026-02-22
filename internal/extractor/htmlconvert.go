package extractor

import (
	"regexp"
	"strings"

	md "github.com/JohannesKaufmann/html-to-markdown"
	"github.com/JohannesKaufmann/html-to-markdown/plugin"
)

var (
	excessiveNewlines = regexp.MustCompile(`\n{3,}`)
	multipleSpaces    = regexp.MustCompile(`  +`)
)

// HTMLToMarkdown converts HTML content to clean markdown for LLM analysis
func HTMLToMarkdown(html string) (string, error) {
	converter := md.NewConverter("", true, nil)

	// Add plugins for better conversion
	converter.Use(plugin.GitHubFlavored())

	// Convert HTML to Markdown
	markdown, err := converter.ConvertString(html)
	if err != nil {
		return "", err
	}

	// Clean up the markdown
	markdown = cleanMarkdown(markdown)

	return markdown, nil
}

// cleanMarkdown removes excessive whitespace and formatting issues
func cleanMarkdown(md string) string {
	// Collapse runs of 3+ newlines down to 2
	md = excessiveNewlines.ReplaceAllString(md, "\n\n")

	// Remove leading/trailing whitespace
	md = strings.TrimSpace(md)

	// Remove common HTML artifacts that might slip through
	md = strings.ReplaceAll(md, "&nbsp;", " ")
	md = strings.ReplaceAll(md, "&lt;", "<")
	md = strings.ReplaceAll(md, "&gt;", ">")
	md = strings.ReplaceAll(md, "&amp;", "&")
	md = strings.ReplaceAll(md, "&quot;", "\"")

	return md
}

// ExtractTextFromHTML extracts clean text from HTML (for non-LLM processing)
func ExtractTextFromHTML(html string) string {
	// Convert to markdown first (which strips tags)
	markdown, err := HTMLToMarkdown(html)
	if err != nil {
		// Fallback: simple tag removal
		return stripHTMLTags(html)
	}

	// Remove markdown formatting for pure text
	text := removeMarkdownFormatting(markdown)

	return text
}

// stripHTMLTags is a simple fallback HTML tag remover
func stripHTMLTags(html string) string {
	// Simple regex-based approach for fallback
	var result strings.Builder
	inTag := false

	for _, char := range html {
		if char == '<' {
			inTag = true
			continue
		}
		if char == '>' {
			inTag = false
			continue
		}
		if !inTag {
			result.WriteRune(char)
		}
	}

	return result.String()
}

// removeMarkdownFormatting strips markdown syntax for pure text extraction
func removeMarkdownFormatting(md string) string {
	text := md

	// Remove headers
	text = strings.ReplaceAll(text, "#", "")

	// Remove bold/italic markers
	text = strings.ReplaceAll(text, "**", "")
	text = strings.ReplaceAll(text, "__", "")
	text = strings.ReplaceAll(text, "*", "")
	text = strings.ReplaceAll(text, "_", "")

	// Remove code blocks
	text = strings.ReplaceAll(text, "`", "")

	// Remove links but keep the text [text](url) -> text
	for strings.Contains(text, "](") {
		start := strings.Index(text, "[")
		if start == -1 {
			break
		}
		mid := strings.Index(text[start:], "](")
		if mid == -1 {
			break
		}
		end := strings.Index(text[start+mid:], ")")
		if end == -1 {
			break
		}

		linkText := text[start+1 : start+mid]
		text = text[:start] + linkText + text[start+mid+end+1:]
	}

	// Collapse multiple spaces
	text = multipleSpaces.ReplaceAllString(text, " ")

	return strings.TrimSpace(text)
}
