package llmparser

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
)

var tagStripper = regexp.MustCompile(`<[^>]*>`)

// Service handles LLM-based parsing
type Service struct {
	ollamaURL     string
	model         string
	client        *http.Client
	promptVersion string
}

// NewService creates new LLM parser service
func NewService(ollamaURL, model string) *Service {
	return &Service{
		ollamaURL:     ollamaURL,
		model:         model,
		promptVersion: DefaultPromptVersion,
		client: &http.Client{
			Timeout: 600 * time.Second,
		},
	}
}

// SetPromptVersion sets the prompt template version to use
func (s *Service) SetPromptVersion(version string) error {
	if _, exists := GetPrompt(version); !exists {
		return fmt.Errorf("prompt version %s not found", version)
	}
	s.promptVersion = version
	return nil
}

// ExtractText converts HTML to plain text
func ExtractText(htmlContent string) string {
	doc, err := html.Parse(strings.NewReader(htmlContent))
	if err != nil {
		return tagStripper.ReplaceAllString(htmlContent, " ")
	}

	var buf bytes.Buffer
	var extract func(*html.Node)
	extract = func(n *html.Node) {
		if n.Type == html.TextNode {
			buf.WriteString(n.Data)
			buf.WriteString(" ")
		}
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style") {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			extract(c)
		}
	}
	extract(doc)

	text := buf.String()
	text = strings.Join(strings.Fields(text), " ")
	return text
}

// OllamaRequest represents request to Ollama API
type OllamaRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
	Stream bool   `json:"stream"`
	Format string `json:"format,omitempty"` // "json" for JSON mode
}

// OllamaResponse represents response from Ollama API
type OllamaResponse struct {
	Response string `json:"response"`
	Done     bool   `json:"done"`
}

// extractJSON extracts JSON from response that may contain markdown code blocks
func extractJSON(text string) string {
	// Try to find JSON in markdown code blocks
	start := strings.Index(text, "```json")
	if start != -1 {
		start += 7 // Skip "```json" + newline
		end := strings.Index(text[start:], "```")
		if end != -1 {
			return text[start : start+end]
		}
	}

	// Try to find plain JSON object
	start = strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start == -1 || end == -1 || start >= end {
		return text
	}

	return text[start : end+1]
}

// containsCJK checks if text contains Chinese, Japanese, or Korean characters
func containsCJK(text string) bool {
	for _, r := range text {
		// Chinese: U+4E00 to U+9FFF (CJK Unified Ideographs)
		// Japanese Hiragana: U+3040 to U+309F
		// Japanese Katakana: U+30A0 to U+30FF
		// Korean Hangul: U+AC00 to U+D7AF
		if (r >= 0x4E00 && r <= 0x9FFF) || // Chinese
			(r >= 0x3040 && r <= 0x309F) || // Hiragana
			(r >= 0x30A0 && r <= 0x30FF) || // Katakana
			(r >= 0xAC00 && r <= 0xD7AF) { // Hangul
			return true
		}
	}
	return false
}

// isRelevant uses language-agnostic pattern matching to filter content
// Looks for structural signals that transcend language barriers
func isRelevant(text string) bool {
	lower := strings.ToLower(text)
	signals := 0
	signalDetails := []string{}

	// Signal 1: Contact information (telegram, email patterns)
	if strings.Contains(lower, "telegram") || strings.Contains(lower, "@") ||
		strings.Contains(lower, "tg:") || strings.Contains(lower, ".onion") {
		signals++
		signalDetails = append(signalDetails, "contact")
	}

	// Signal 2: Pricing/currency patterns (works across languages)
	currencyPattern := regexp.MustCompile(`(\$|€|₽|¥|руб|btc|eth|xmr|usdt)\s*\d+|\d+\s*(\$|€|₽|¥|руб|btc|eth|xmr|usdt)`)
	if currencyPattern.MatchString(lower) {
		signals++
		signalDetails = append(signalDetails, "currency")
	}

	// Signal 3: Crypto addresses (bitcoin/monero patterns)
	cryptoPattern := regexp.MustCompile(`\b[13][a-km-zA-HJ-NP-Z1-9]{25,34}\b|4[0-9AB][1-9A-HJ-NP-Za-km-z]{93}`)
	if cryptoPattern.MatchString(text) {
		signals++
		signalDetails = append(signalDetails, "crypto")
	}

	// Signal 4: Multiple URLs/links (services often list multiple contacts)
	urlCount := strings.Count(lower, "http://") + strings.Count(lower, "https://")
	if urlCount >= 2 {
		signals++
		signalDetails = append(signalDetails, fmt.Sprintf("urls(%d)", urlCount))
	}

	// Signal 5: Service-related patterns (price lists, tables, structured offers)
	servicePattern := regexp.MustCompile(`\d+\s*(hours?|days?|gb|tb|req/s|rps|gbps|час|день|дн|гб)`)
	if servicePattern.MatchString(lower) {
		signals++
		signalDetails = append(signalDetails, "service")
	}

	// Minimum content length (avoid empty pages, navigation-only)
	// if len(text) < 200 {
	// 	fmt.Printf("  [FILTER] Content too short: %d chars < 200\n", len(text))
	// 	return false
	// }

	// Need at least 1 signal to be considered relevant (lowered from 2 for dark web forums)
	// Combined with 200+ char minimum, this balances precision vs recall
	result := signals >= 1
	if result {
		fmt.Printf("  [FILTER] ✓ PASSED - signals=%d %v\n", signals, signalDetails)
	} else {
		fmt.Printf("  [FILTER] ✗ BLOCKED - signals=%d %v (need 1+)\n", signals, signalDetails)
	}

	return result
}

// ParseBatch processes HTML content and returns multiple validated findings
// This is the Phase 2 improved version with:
// - JSON mode enabled
// - Batch processing (multiple findings per chunk)
// - Context injection
// - Hallucination guard validation
func (s *Service) ParseBatch(ctx context.Context, url, htmlContent string, contextHeader string) ([]*LLMExtracted, error) {
	// Convert HTML to clean Markdown
	markdown, err := ConvertHTMLToMarkdown(htmlContent)
	if err != nil {
		fmt.Printf("  [LLM] Warning: Markdown conversion failed, using fallback: %v\n", err)
		markdown = ExtractText(htmlContent)
	}

	// Pre-filter: Check if content is relevant
	if !isRelevant(markdown) {
		return nil, fmt.Errorf("content not relevant - skipping LLM processing")
	}

	// Extract page title for context if not provided
	if contextHeader == "" {
		pageTitle := extractPageTitle(markdown)
		contextHeader = fmt.Sprintf("Source: %s | Page: %s", url, pageTitle)
	}

	fmt.Printf("  [LLM] Markdown length: %d chars\n", len(markdown))
	fmt.Printf("  [LLM] Context header: %s\n", contextHeader)

	// Chunk the markdown with context awareness (smaller chunks for small models)
	chunks := ChunkMarkdown(markdown, contextHeader, 900)
	fmt.Printf("  [LLM] Split into %d chunks\n", len(chunks))

	// Process all chunks and collect findings
	allFindings := []*LLMExtracted{}
	
	for i, chunk := range chunks {
		fmt.Printf("  [LLM] Processing chunk %d/%d (%d chars)\n", i+1, len(chunks), len(chunk.Text))
		
		// Unescape markdown special characters to help small models better understand content
		unescapedText := UnescapeMarkdown(chunk.Text)
		fmt.Printf("  [LLM] After unescaping: %d chars (changed: %t)\n", len(unescapedText), unescapedText != chunk.Text)
		
		// Context injection: Prepend context header to chunk
		contextualChunk := fmt.Sprintf("CONTEXT: %s\n\nCONTENT TO ANALYZE:\n%s", contextHeader, unescapedText)
		
		// Create fresh context with timeout for EACH chunk (not shared timeout)
		chunkCtx, chunkCancel := context.WithTimeout(context.Background(), 120*time.Second)
		
		// Get findings from this chunk
		findings, err := s.processChunkBatch(chunkCtx, url, contextualChunk)
		chunkCancel()
		
		if err != nil {
			fmt.Printf("  [LLM] Chunk %d error: %v\n", i+1, err)
			continue
		}
		
		fmt.Printf("  [LLM] Chunk %d extracted %d findings\n", i+1, len(findings))
		allFindings = append(allFindings, findings...)
	}

	if len(allFindings) == 0 {
		return nil, fmt.Errorf("no valid findings extracted from any chunk")
	}

	fmt.Printf("  [LLM] Total findings across all chunks: %d\n", len(allFindings))
	return allFindings, nil
}

// processChunkBatch processes a single chunk and returns validated findings
func (s *Service) processChunkBatch(ctx context.Context, url, text string) ([]*LLMExtracted, error) {
	// Get prompt template
	promptTemplate, _ := GetPrompt(s.promptVersion)
	prompt := fmt.Sprintf(promptTemplate, text)

	fmt.Printf("  [LLM] Using prompt version: %s\n", s.promptVersion)

	reqBody := OllamaRequest{
		Model:  s.model,
		Prompt: prompt,
		Stream: false,
		Format: "json", // Enable JSON mode
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", s.ollamaURL+"/api/generate", bytes.NewReader(jsonData))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ollama error %d: %s", resp.StatusCode, body)
	}

	var ollamaResp OllamaResponse
	if err := json.NewDecoder(resp.Body).Decode(&ollamaResp); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	fmt.Printf("  [LLM] Raw response preview: %s...\n", ollamaResp.Response[:min(200, len(ollamaResp.Response))])

	jsonStr := extractJSON(ollamaResp.Response)

	// Parse batch response
	var response LLMResponse
	if err := json.Unmarshal([]byte(jsonStr), &response); err != nil {
		// Fallback: Try old single-finding format for backward compatibility
		var singleFinding ThreatFinding
		if err2 := json.Unmarshal([]byte(jsonStr), &singleFinding); err2 == nil {
			response.Findings = []ThreatFinding{singleFinding}
			fmt.Printf("  [LLM] Using legacy single-finding format\n")
		} else {
			return nil, fmt.Errorf("parse LLM JSON: %w (response: %s)", err, jsonStr)
		}
	}

	// Check for explicit not-relevant response
	if !response.Relevant && len(response.Findings) == 0 {
		return nil, fmt.Errorf("LLM determined content not relevant")
	}

	fmt.Printf("  [LLM] Extracted %d findings from response\n", len(response.Findings))

	// Validate and convert findings
	results := []*LLMExtracted{}
	for i, finding := range response.Findings {
		// Populate source chunk for verification (truncate if very long)
		finding.SourceChunk = text
		if len(finding.SourceChunk) > 5000 {
			finding.SourceChunk = finding.SourceChunk[:5000] + "... [truncated]"
		}
		
		// Apply hallucination guard
		validation := ValidateFinding(&finding)
		
		// Log validation warnings
		if len(validation.WarningFlags) > 0 {
			fmt.Printf("  [LLM] Finding %d validation warnings: %v\n", i+1, validation.WarningFlags)
		}
		
		// Skip invalid findings
		if !validation.IsValid {
			fmt.Printf("  [LLM] Finding %d marked invalid, skipping\n", i+1)
			continue
		}
		
		// Convert to LLMExtracted with confidence score
		extracted := ConvertFindingToExtracted(finding, url, validation)
		results = append(results, extracted)
		
		fmt.Printf("  [LLM] Finding %d: [%s] %s (confidence: %s)\n", 
			i+1, extracted.ItemType, extracted.Title, extracted.Confidence)
	}

	return results, nil
}
