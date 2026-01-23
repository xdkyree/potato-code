package llmparser

import (
	"fmt"
	"regexp"
	"strings"

	md "github.com/JohannesKaufmann/html-to-markdown"
)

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
func ChunkMarkdown(markdown string, contextTitle string, targetSize int) []Chunk {
	if targetSize <= 0 {
		targetSize = 1700 // Default target size
	}
	
	const overlapSize = 200
	const minChunkSize = 1600
	const maxChunkSize = 1800
	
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
	
	for _, para := range paragraphs {
		// Also check for horizontal rules which indicate major sections
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		
		testChunk := currentChunk
		if testChunk != "" {
			testChunk += "\n\n"
		}
		testChunk += para
		
		// If adding this paragraph exceeds max size, save current chunk
		if len(testChunk) > maxChunkSize && currentChunk != "" {
			chunks = append(chunks, Chunk{
				Text:  currentChunk,
				Index: len(chunks),
			})
			
			// Start new chunk with overlap from previous chunk
			overlap := extractOverlap(currentChunk, overlapSize)
			currentChunk = overlap
			if overlap != "" {
				currentChunk += "\n\n"
			}
			currentChunk += para
		} else {
			currentChunk = testChunk
		}
		
		// If current chunk is at or above minimum size and we have more paragraphs,
		// consider creating a chunk boundary
		if len(currentChunk) >= minChunkSize {
			// Look ahead - if next paragraph would make us too large, cut here
			// This is handled in the next iteration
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
