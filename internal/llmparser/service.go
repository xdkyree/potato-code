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
}

// OllamaResponse represents response from Ollama API
type OllamaResponse struct {
	Response string `json:"response"`
	Done     bool   `json:"done"`
}

// Parse sends HTML to LLM and gets structured extraction
func (s *Service) Parse(ctx context.Context, url, htmlContent string) (*LLMExtracted, error) {
	// Convert HTML to clean Markdown
	markdown, err := ConvertHTMLToMarkdown(htmlContent)
	if err != nil {
		// Fallback to old text extraction if conversion fails
		fmt.Printf("  [LLM] Warning: Markdown conversion failed, using fallback: %v\n", err)
		markdown = ExtractText(htmlContent)
	}

	// Pre-filter: Check if content is relevant
	if !isRelevant(markdown) {
		return nil, fmt.Errorf("content not relevant - skipping LLM processing")
	}

	// Extract a simple page title for context (first heading or first line)
	pageTitle := extractPageTitle(markdown)
	
	fmt.Printf("  [LLM] Markdown length: %d chars\n", len(markdown))
	fmt.Printf("  [LLM] Page title: %s\n", pageTitle)

	// Chunk the markdown with context awareness
	chunks := ChunkMarkdown(markdown, pageTitle, 1700)
	fmt.Printf("  [LLM] Split into %d chunks\n", len(chunks))

	// Process each chunk and aggregate results
	// For now, we'll process the first chunk only to maintain compatibility
	// TODO: In future, process all chunks and merge results
	chunk := chunks[0]
	text := FormatChunkWithContext(chunk)

	fmt.Printf("  [LLM] Processing chunk %d/%d (%d chars)\n", chunk.Index+1, chunk.TotalChunks, len(text))
	fmt.Printf("  [LLM] Text preview: %s...\n", text[:min(200, len(text))])

	// Get prompt template
	promptTemplate, _ := GetPrompt(s.promptVersion)
	prompt := fmt.Sprintf(promptTemplate, text)

	fmt.Printf("  [LLM] Using prompt version: %s\n", s.promptVersion)
	fmt.Printf("  [LLM] Full prompt length: %d chars\n", len(prompt))

	reqBody := OllamaRequest{
		Model:  s.model,
		Prompt: prompt,
		Stream: false,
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

	fmt.Printf("  [LLM] Sending request to Ollama...\n")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama request: %w", err)
	}
	fmt.Printf("  [LLM] Received response from Ollama\n")
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ollama error %d: %s", resp.StatusCode, body)
	}

	var ollamaResp OllamaResponse
	if err := json.NewDecoder(resp.Body).Decode(&ollamaResp); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	fmt.Printf("  [LLM] Raw response: %s\n", ollamaResp.Response)

	jsonStr := extractJSON(ollamaResp.Response)

	// Check if content is relevant (if "relevant": false, LLM determined it's not relevant)
	var relevanceCheck struct {
		Relevant *bool `json:"relevant"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &relevanceCheck); err == nil {
		if relevanceCheck.Relevant != nil && !*relevanceCheck.Relevant {
			return nil, fmt.Errorf("LLM determined content not relevant")
		}
	}

	var extracted struct {
		ThreadTitle string   `json:"thread_title"`
		Author      string   `json:"author"`
		Contacts    []string `json:"contacts"`
		Pricing     string   `json:"pricing"`
		Content     string   `json:"content"`
		ThreatLevel string   `json:"threat_level"`
		Tags        []string `json:"tags"`
	}

	if err := json.Unmarshal([]byte(jsonStr), &extracted); err != nil {
		return nil, fmt.Errorf("parse LLM JSON: %w (response: %s)", err, jsonStr)
	}

	// Check if content contains CJK characters and wasn't translated
	if containsCJK(extracted.Content) {
		fmt.Printf("  [LLM] ⚠️  Detected CJK characters in content, retrying with translation-focused prompt...\n")
		
		// Retry with explicit translation instruction
		translationPrompt := fmt.Sprintf(`The following text is in Chinese, Japanese, or Korean. First translate it to English, then extract the following information in JSON format:

{
  "thread_title": "translated title",
  "author": "author username",
  "contacts": ["telegram:", "email:", etc],
  "pricing": "price information",
  "content": "FULL TRANSLATION TO ENGLISH of the main content",
  "threat_level": "high/medium/low",
  "tags": ["relevant", "tags"]
}

IMPORTANT: The "content" field MUST be translated to English. Do not keep Chinese/Japanese/Korean text.

Text to translate and analyze:
%s`, text)

		retryReqBody := OllamaRequest{
			Model:  s.model,
			Prompt: translationPrompt,
			Stream: false,
		}

		retryJsonData, err := json.Marshal(retryReqBody)
		if err == nil {
			retryReq, err := http.NewRequestWithContext(ctx, "POST", s.ollamaURL+"/api/generate", bytes.NewReader(retryJsonData))
			if err == nil {
				retryReq.Header.Set("Content-Type", "application/json")
				retryResp, err := s.client.Do(retryReq)
				if err == nil {
					defer retryResp.Body.Close()
					if retryResp.StatusCode == 200 {
						var retryOllamaResp OllamaResponse
						if err := json.NewDecoder(retryResp.Body).Decode(&retryOllamaResp); err == nil {
							retryJsonStr := extractJSON(retryOllamaResp.Response)
							var retryExtracted struct {
								ThreadTitle string   `json:"thread_title"`
								Author      string   `json:"author"`
								Contacts    []string `json:"contacts"`
								Pricing     string   `json:"pricing"`
								Content     string   `json:"content"`
								ThreatLevel string   `json:"threat_level"`
								Tags        []string `json:"tags"`
							}
							if err := json.Unmarshal([]byte(retryJsonStr), &retryExtracted); err == nil {
								// Check if retry produced better translation
								if !containsCJK(retryExtracted.Content) {
									fmt.Printf("  [LLM] ✓ Retry successful - CJK content translated to English\n")
									extracted = retryExtracted
								} else {
									fmt.Printf("  [LLM] ⚠️  Retry still contains CJK - using original response\n")
								}
							}
						}
					}
				}
			}
		}
	}

	return &LLMExtracted{
		URL:         url,
		ExtractedAt: time.Now(),
		ThreadTitle: extracted.ThreadTitle,
		Author:      extracted.Author,
		Contacts:    extracted.Contacts,
		Pricing:     extracted.Pricing,
		Content:     extracted.Content,
		ThreatLevel: extracted.ThreatLevel,
		Tags:        extracted.Tags,
	}, nil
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
