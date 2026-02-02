package llmparser

import (
	"fmt"
	"regexp"
	"strings"

	md "github.com/JohannesKaufmann/html-to-markdown"
)

// UnescapeMarkdown removes markdown escape sequences to make text more readable for LLM
// This helps small models better understand content with escaped characters
func UnescapeMarkdown(text string) string {
	// Remove backslash escapes for common markdown special characters
	replacements := map[string]string{
		"\\_": "_",  // Escaped underscores
		"\\|": "|",  // Escaped pipes
		"\\*": "*",  // Escaped asterisks
		"\\[": "[",  // Escaped brackets
		"\\]": "]",
		"\\(": "(",  // Escaped parentheses
		"\\)": ")",
		"\\#": "#",  // Escaped hashes
		"\\`": "`",  // Escaped backticks
		"\\-": "-",  // Escaped dashes (in some contexts)
	}
	
	result := text
	for escaped, unescaped := range replacements {
		result = strings.ReplaceAll(result, escaped, unescaped)
	}
	
	return result
}

var converter *md.Converter

func init() {
	// Initialize HTML to Markdown converter with custom options
	converter = md.NewConverter("", true, nil)
	
	// Configure to strip unnecessary elements
	converter.Remove("script")
	converter.Remove("style")
	converter.Remove("noscript")
	converter.Remove("iframe")
	
	// Keep link text but optionally strip href
	// Images will be converted to alt text or removed if no alt
}

// ConvertHTMLToMarkdown converts HTML to clean Markdown
// Strips images, scripts, and unnecessary elements to reduce token count
func ConvertHTMLToMarkdown(htmlContent string) (string, error) {
	markdown, err := converter.ConvertString(htmlContent)
	if err != nil {
		return "", fmt.Errorf("failed to convert HTML to markdown: %w", err)
	}

	// Post-processing to clean up the markdown
	markdown = cleanMarkdown(markdown)
	
	return markdown, nil
}

// cleanMarkdown performs additional cleanup on markdown
func cleanMarkdown(markdown string) string {
	// Remove image links but keep alt text
	// Pattern: ![alt text](url) -> alt text
	lines := strings.Split(markdown, "\n")
	cleaned := make([]string, 0, len(lines))
	
	for _, line := range lines {
		// Skip lines that are just images with no alt text
		if strings.HasPrefix(strings.TrimSpace(line), "![](") {
			continue
		}
		
		// Convert image with alt text to just the alt text
		if strings.Contains(line, "![") {
			// Simple replacement - extract text between ![ and ]
			for strings.Contains(line, "![") {
				start := strings.Index(line, "![")
				end := strings.Index(line[start:], "]")
				if end == -1 {
					break
				}
				end += start
				
				// Find the URL part
				urlStart := end + 1
				if urlStart < len(line) && line[urlStart] == '(' {
					urlEnd := strings.Index(line[urlStart:], ")")
					if urlEnd != -1 {
						urlEnd += urlStart
						// Extract alt text
						altText := line[start+2 : end]
						// Replace the entire image markdown with just alt text
						line = line[:start] + altText + line[urlEnd+1:]
					} else {
						break
					}
				} else {
					break
				}
			}
		}
		
		cleaned = append(cleaned, line)
	}
	
	markdown = strings.Join(cleaned, "\n")
	
	// Remove excessive blank lines (more than 2 consecutive)
	markdown = regexp.MustCompile(`\n{3,}`).ReplaceAllString(markdown, "\n\n")
	
	// Remove excessive whitespace within lines
	markdown = regexp.MustCompile(`[ \t]+`).ReplaceAllString(markdown, " ")
	
	return strings.TrimSpace(markdown)
}

// Chunk represents a text segment with metadata
type Chunk struct {
	Text      string
	Index     int
	TotalChunks int
	Context   string // Page/thread title for context injection
}

// ChunkMarkdown splits markdown into context-aware chunks
// Splits at ~1600-1800 chars on paragraph boundaries with 200-char overlap
// Enhanced to avoid splitting service offerings mid-description
func ChunkMarkdown(markdown string, contextTitle string, targetSize int) []Chunk {
	if targetSize <= 0 {
		targetSize = 900 // Smaller default for small models
	}
	
	const overlapSize = 250  // Balanced overlap
	const minChunkSize = 800
	const maxChunkSize = 1000
	
	// If content is small enough, return as single chunk
	if len(markdown) <= maxChunkSize {
		return []Chunk{
			{
				Text:        markdown,
				Index:       0,
				TotalChunks: 1,
				Context:     contextTitle,
			},
		}
	}
	
	// Split on double newlines (paragraph boundaries) first
	paragraphs := strings.Split(markdown, "\n\n")
	
	chunks := []Chunk{}
	currentChunk := ""
	
	for paraIdx, para := range paragraphs {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		
		testChunk := currentChunk
		if testChunk != "" {
			testChunk += "\n\n"
		}
		testChunk += para
		
		// Check if this paragraph looks like a service boundary (author name, heading)
		// Examples: "DDoS_Master_Pro2026-01-20", "## Budget-Friendly Stresser Service"
		isServiceBoundary := isServiceHeader(para)
		
		// If adding this paragraph exceeds max size, save current chunk
		if len(testChunk) > maxChunkSize && currentChunk != "" {
			// Don't split if we're in the middle of a service description
			// Look ahead to see if next paragraph is a service boundary
			nextIsServiceBoundary := false
			if paraIdx+1 < len(paragraphs) {
				nextPara := strings.TrimSpace(paragraphs[paraIdx+1])
				nextIsServiceBoundary = isServiceHeader(nextPara)
			}
			
			// If current paragraph is a service header, try to include it in next chunk
			// Otherwise, if we've hit a natural boundary, chunk here
			if isServiceBoundary || (!nextIsServiceBoundary && len(currentChunk) >= minChunkSize) {
				chunks = append(chunks, Chunk{
					Text:  currentChunk,
					Index: len(chunks),
				})
				
				// Start new chunk with enhanced overlap
				overlap := extractServiceAwareOverlap(currentChunk, overlapSize)
				currentChunk = overlap
				if overlap != "" {
					currentChunk += "\n\n"
				}
				currentChunk += para
			} else {
				// Include this paragraph to avoid splitting a service
				currentChunk = testChunk
			}
		} else {
			currentChunk = testChunk
		}
	}
	
	// Add remaining content as final chunk
	if currentChunk != "" {
		chunks = append(chunks, Chunk{
			Text:  currentChunk,
			Index: len(chunks),
		})
	}
	
	// Update total chunks count and add context to all chunks
	totalChunks := len(chunks)
	for i := range chunks {
		chunks[i].TotalChunks = totalChunks
		chunks[i].Context = contextTitle
	}
	
	return chunks
}

// isServiceHeader detects if a paragraph looks like a service/post header
// Examples: author names, headings with service keywords
func isServiceHeader(para string) bool {
	// Check for markdown headings
	if strings.HasPrefix(para, "#") {
		return true
	}
	
	// Check for author name patterns (often have underscores and dates)
	// Example: "DDoS_Master_Pro2026-01-20" or "StressTester_Elite2026-01-21"
	authorPattern := regexp.MustCompile(`^[A-Za-z_]+\d{4}-\d{2}-\d{2}`)
	if authorPattern.MatchString(para) {
		return true
	}
	
	// Check for service indicator keywords at start of paragraph
	serviceKeywords := []string{
		"Premium ", "Professional ", "Budget-", "Enterprise-",
		"DDoS ", "Stresser ", "Botnet ", "Ransomware ",
		"Offering ", "Selling ", "Available:",
	}
	
	for _, keyword := range serviceKeywords {
		if strings.HasPrefix(para, keyword) {
			return true
		}
	}
	
	return false
}

// extractServiceAwareOverlap extracts overlap that tries to include complete service context
func extractServiceAwareOverlap(text string, overlapSize int) string {
	if len(text) <= overlapSize {
		return text
	}
	
	// Start from overlapSize characters before the end
	start := len(text) - overlapSize
	
	// Try to find a service boundary (heading, author name) to start from
	remaining := text[start:]
	
	// Look for markdown headings
	headingIdx := strings.Index(remaining, "\n##")
	if headingIdx != -1 && headingIdx < overlapSize/2 {
		start = start + headingIdx + 1
		return strings.TrimSpace(text[start:])
	}
	
	// Otherwise, find word boundary
	idx := strings.IndexAny(remaining, " \n\t")
	if idx != -1 && idx < 50 {
		start = start + idx + 1
	}
	
	return strings.TrimSpace(text[start:])
}

// extractOverlap extracts the last ~overlapSize characters from text
// Tries to break at word boundary
func extractOverlap(text string, overlapSize int) string {
	if len(text) <= overlapSize {
		return text
	}
	
	// Start from overlapSize characters before the end
	start := len(text) - overlapSize
	
	// Find the first word boundary (space or newline) after start position
	remaining := text[start:]
	idx := strings.IndexAny(remaining, " \n\t")
	if idx != -1 && idx < 50 { // Don't go too far forward
		start = start + idx + 1
	}
	
	return strings.TrimSpace(text[start:])
}

// FormatChunkWithContext formats a chunk with context header for LLM
func FormatChunkWithContext(chunk Chunk) string {
	if chunk.TotalChunks == 1 {
		// Single chunk - just add simple context
		if chunk.Context != "" {
			return fmt.Sprintf("[Context: %s]\n\n%s", chunk.Context, chunk.Text)
		}
		return chunk.Text
	}
	
	// Multiple chunks - add position info
	header := fmt.Sprintf("[Context: %s - Part %d of %d]\n\n",
		chunk.Context,
		chunk.Index+1,
		chunk.TotalChunks)
	
	return header + chunk.Text
}

// extractPageTitle extracts a title from markdown content
// Looks for first heading or uses first line
func extractPageTitle(markdown string) string {
	lines := strings.Split(markdown, "\n")
	
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		
		// Check for markdown heading
		if strings.HasPrefix(line, "#") {
			// Remove # symbols and trim
			title := strings.TrimLeft(line, "# ")
			title = strings.TrimSpace(title)
			if len(title) > 100 {
				title = title[:100] + "..."
			}
			return title
		}
		
		// If no heading found, use first substantial line
		if len(line) > 10 {
			if len(line) > 100 {
				line = line[:100] + "..."
			}
			return line
		}
	}
	
	return "Unknown Page"
}
