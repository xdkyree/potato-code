package llmparser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"
)

// ErrIrrelevantContent is returned when LLM determines content is not threat-related
// This is a permanent decision and should not be retried
var ErrIrrelevantContent = errors.New("content marked as irrelevant by LLM (likely directory or login page)")

// OllamaService handles Ollama API calls
type OllamaService struct {
	url    string
	model  string
	client *http.Client
}

// CheckHealth verifies Ollama is accessible
func (s *OllamaService) CheckHealth(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "GET", s.url+"/api/version", nil)
	if err != nil {
		return fmt.Errorf("failed to create health check request: %w", err)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("Ollama not accessible at %s: %w", s.url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Ollama health check failed: status %d", resp.StatusCode)
	}

	return nil
}

// NewOllamaService creates a new Ollama service
func NewOllamaService(url, model string) *OllamaService {
	if model == "" {
		model = "llama3.2:3b"
	}
	return &OllamaService{
		url:   url,
		model: model,
		client: &http.Client{
			Timeout: 600 * time.Second, // 10 minutes for large models over slow connections
			Transport: &http.Transport{
				DialContext: (&net.Dialer{
					Timeout:   10 * time.Second, // Connection timeout
					KeepAlive: 30 * time.Second,
				}).DialContext,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 180 * time.Second, // 3 minutes for response headers
				ExpectContinueTimeout: 1 * time.Second,
				MaxIdleConns:          10,
				IdleConnTimeout:       90 * time.Second,
			},
		},
	}
}

// OllamaRequest represents the request to Ollama API
type OllamaRequest struct {
	Model   string                 `json:"model"`
	Prompt  string                 `json:"prompt"`
	Stream  bool                   `json:"stream"`
	Options map[string]interface{} `json:"options,omitempty"`
}

// OllamaResponse represents the response from Ollama
type OllamaResponse struct {
	Response string `json:"response"`
}

// isReasoningModel checks if the model supports reasoning/thinking mode
func isReasoningModel(model string) bool {
	modelLower := strings.ToLower(model)
	reasoningModels := []string{
		"deepseek-r1",
		"qwq",
		"qwen-qwq",
		"deepthink",
		"r1",
		"gpt-oss", // GPT OSS reasoning models
	}
	for _, rm := range reasoningModels {
		if strings.Contains(modelLower, rm) {
			return true
		}
	}
	return false
}

// isGPTOSSModel checks if the model is a GPT OSS variant (expects "medium" instead of boolean)
func isGPTOSSModel(model string) bool {
	modelLower := strings.ToLower(model)
	return strings.Contains(modelLower, "gpt") && strings.Contains(modelLower, "oss")
}

// getThinkingValue returns the appropriate thinking value for the model
func getThinkingValue(model string) interface{} {
	if isGPTOSSModel(model) {
		return "medium" // GPT OSS expects string "medium"
	}
	return true // Most other models expect boolean true
}

// ThreatIntel represents simplified threat intelligence extracted from content
type ThreatIntel struct {
	Relevant   bool   `json:"relevant"`    // Whether content is relevant (not a directory/login page)
	Category   string `json:"category"`    // "DDoS", "Ransomware", "Leak", "Market", "Botnet", "Unknown"
	Actor      string `json:"actor"`       // Group name or User alias
	Intent     string `json:"intent"`      // "Selling", "Recruiting", "Attacking", "Advertising"
	Price      string `json:"price"`       // e.g., "$50/month", "Lifetime", "Free"
	Target     string `json:"target"`      // Domain, IP, or Org being attacked
	BotnetName string `json:"botnet_name"` // e.g., "Mirai", "Qbot", "Custom"
	Method     string `json:"method"`      // e.g., "UDP Flood", "HTTP-GET", "SYN Flood"
	Port       string `json:"port"`        // e.g., "80", "443", "53"
	Confidence int    `json:"confidence"`  // 1-100
	Summary    string `json:"summary"`     // One sentence summary
}

// Analyze extracts threat intelligence from content using Ollama
func (s *OllamaService) Analyze(ctx context.Context, url, content string, keywords []string) (*LLMExtracted, error) {
	const maxChunkSize = 4000 // Characters per chunk
	const overlapSize = 500   // Overlap to avoid losing context at boundaries

	// Split content into chunks with overlap
	chunks := splitIntoChunks(content, maxChunkSize, overlapSize)

	var allResults []*ThreatIntel
	var relevantFound bool
	var lastError error
	var successfulChunks int

	// Process each chunk
	for i, chunk := range chunks {
		chunkNum := i + 1
		totalChunks := len(chunks)

		intel, err := s.analyzeChunk(ctx, chunk, keywords, chunkNum, totalChunks)
		if err != nil {
			// Save the last error for reporting
			lastError = err
			log.Printf("Error analyzing chunk %d/%d: %v", chunkNum, totalChunks, err)
			continue
		}

		// Successfully analyzed this chunk
		successfulChunks++

		if intel != nil && intel.Relevant {
			relevantFound = true
			allResults = append(allResults, intel)
		}
	}

	// If no chunks were successfully analyzed, return the error (likely network/API issue)
	if successfulChunks == 0 && lastError != nil {
		return nil, fmt.Errorf("failed to analyze any chunks: %w", lastError)
	}

	// If chunks were analyzed but no relevant intelligence found
	if !relevantFound {
		return nil, ErrIrrelevantContent
	}

	// Merge results from all chunks
	merged := mergeIntelligence(allResults)

	// Convert to LLMExtracted format
	result := &LLMExtracted{
		URL:         url,
		ExtractedAt: time.Now(),
		ItemType:    merged.Category,
		Title:       merged.Summary,
		Vendor:      merged.Actor,
		Contacts:    []string{},
		Price:       merged.Price,
		Currency:    "",
		Description: fmt.Sprintf("%s - Target: %s, Method: %s, Botnet: %s", merged.Intent, merged.Target, merged.Method, merged.BotnetName),
		ThreatLevel: assessThreatLevel(merged.Category),
		ServiceType: []string{strings.ToLower(merged.Category)},
		SourceChunk: content[:min(1000, len(content))],
		Confidence:  fmt.Sprintf("%d%%", merged.Confidence),
	}

	return result, nil
}

// analyzeChunk processes a single chunk of content
func (s *OllamaService) analyzeChunk(ctx context.Context, chunk string, keywords []string, chunkNum, totalChunks int) (*ThreatIntel, error) {
	// Create a per-chunk timeout context (5 minutes per chunk)
	chunkCtx, cancel := context.WithTimeout(ctx, 300*time.Second)
	defer cancel()

	// Build prompt with chunk info
	prompt := buildChunkPrompt(chunk, keywords, chunkNum, totalChunks)

	// Log the full prompt
	log.Printf("\n=== LLM PROMPT (Chunk %d/%d) ===", chunkNum, totalChunks)
	log.Printf("%s", prompt)
	log.Printf("=== END PROMPT ===\n")

	// Create Ollama request
	reqBody := OllamaRequest{
		Model:  s.model,
		Prompt: prompt,
		Stream: false,
	}

	// Enable thinking mode for reasoning models
	if isReasoningModel(s.model) {
		reqBody.Options = map[string]interface{}{
			"thinking": getThinkingValue(s.model),
		}
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// Ollama API URL
	apiURL := fmt.Sprintf("%s/api/generate", s.url)

	req, err := http.NewRequestWithContext(chunkCtx, "POST", apiURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	log.Printf("Sending request to Ollama (chunk %d/%d)...", chunkNum, totalChunks)
	resp, err := s.client.Do(req)
	if err != nil {
		log.Printf("Failed to send request to Ollama: %v", err)
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	log.Printf("Received response from Ollama (chunk %d/%d), status: %d", chunkNum, totalChunks, resp.StatusCode)

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("Ollama API error (status %d): %s", resp.StatusCode, string(body))
	}

	// Parse response
	var ollamaResp OllamaResponse
	if err := json.NewDecoder(resp.Body).Decode(&ollamaResp); err != nil {
		log.Printf("Failed to decode Ollama response: %v", err)
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	log.Printf("Successfully decoded Ollama response (chunk %d/%d), length: %d bytes", chunkNum, totalChunks, len(ollamaResp.Response))

	if ollamaResp.Response == "" {
		return nil, fmt.Errorf("no response from Ollama")
	}

	responseText := ollamaResp.Response

	// Log the full response
	log.Printf("\n=== LLM RESPONSE (Chunk %d/%d) ===", chunkNum, totalChunks)
	log.Printf("%s", responseText)
	log.Printf("=== END RESPONSE ===\n")

	// Extract JSON from response
	jsonText := extractJSON(responseText)
	log.Printf("Extracted JSON: %s", jsonText)

	// Parse threat intel
	var intel ThreatIntel
	if err := json.Unmarshal([]byte(jsonText), &intel); err != nil {
		return nil, fmt.Errorf("failed to parse threat intel: %w (response: %s)", err, jsonText)
	}

	return &intel, nil
}

// splitIntoChunks divides content into overlapping chunks
func splitIntoChunks(content string, chunkSize, overlap int) []string {
	if len(content) <= chunkSize {
		return []string{content}
	}

	var chunks []string
	start := 0

	for start < len(content) {
		end := start + chunkSize
		if end > len(content) {
			end = len(content)
		}

		chunks = append(chunks, content[start:end])

		// Move start forward, accounting for overlap
		start += chunkSize - overlap

		// If we're near the end, just take the rest
		if start+overlap >= len(content) && end < len(content) {
			chunks = append(chunks, content[end:])
			break
		}
	}

	return chunks
}

// mergeIntelligence combines results from multiple chunks
func mergeIntelligence(results []*ThreatIntel) *ThreatIntel {
	if len(results) == 0 {
		return &ThreatIntel{Relevant: false}
	}

	if len(results) == 1 {
		return results[0]
	}

	// Find the result with highest confidence
	best := results[0]
	for _, r := range results[1:] {
		if r.Confidence > best.Confidence {
			best = r
		}
	}

	// Merge information from other chunks
	merged := *best // Copy best result

	for _, r := range results {
		if r == best {
			continue
		}

		// Collect additional actors
		if r.Actor != "" && r.Actor != merged.Actor {
			if merged.Actor == "" {
				merged.Actor = r.Actor
			} else if !strings.Contains(merged.Actor, r.Actor) {
				merged.Actor += ", " + r.Actor
			}
		}

		// Collect additional targets
		if r.Target != "" && r.Target != merged.Target {
			if merged.Target == "" {
				merged.Target = r.Target
			} else if !strings.Contains(merged.Target, r.Target) {
				merged.Target += ", " + r.Target
			}
		}

		// Prefer non-empty botnet names
		if merged.BotnetName == "" && r.BotnetName != "" {
			merged.BotnetName = r.BotnetName
		}

		// Prefer non-empty methods
		if merged.Method == "" && r.Method != "" {
			merged.Method = r.Method
		}

		// Prefer specific prices over empty
		if merged.Price == "" && r.Price != "" {
			merged.Price = r.Price
		}
	}

	return &merged
}

// buildChunkPrompt creates a prompt for analyzing a chunk
func buildChunkPrompt(content string, keywords []string, chunkNum, totalChunks int) string {
	keywordList := "None"
	if len(keywords) > 0 {
		keywordList = strings.Join(keywords, ", ")
	}

	chunkInfo := ""
	if totalChunks > 1 {
		chunkInfo = fmt.Sprintf("\n**Note:** This is chunk %d of %d from a larger document. Analyze this section independently.", chunkNum, totalChunks)
	}

	return fmt.Sprintf(`### SYSTEM INSTRUCTION
You are an expert Threat Intelligence Analyst. Your goal is to extract **actionable** threat intelligence from dark web content.

**CRITICAL RULE:**
You must filter out "Link Directories" (lists of onion links, Hidden Wikis, Indexes). These are NOT threats. They are just navigation pages.

### INPUT DATA
**Keywords to Monitor:** %s%s
**Content:**
%s

### REASONING STEPS
1. **Type Analysis:** Is this page primarily a *list of links* (Directory/Wiki) or a *Login Page*?
   - If YES: Stop. Return {"relevant": false}.
2. **Relevance Check:** Does the content strictly contain at least one of the "Keywords to Monitor" or strongly semantically relate to them in a *meaningful* context (buying/selling/discussing)?
   - If NO: Stop. Return {"relevant": false}.
3. **Extraction:** If relevant, extract the details.

### OUTPUT FORMAT
Return valid JSON only. No markdown.

If IRRELEVANT (Directory, Login Page, or Off-topic), return:
{
  "relevant": false
}

If RELEVANT, return:
{
  "relevant": true,
  "category": "DDoS|Ransomware|Leak|Market|Botnet|Phishing|Malware|Unknown",
  "actor": "string or null",
  "intent": "Selling|Recruiting|Attacking|Advertising|Discussion",
  "price": "string or null",
  "target": "string (IP/Domain/Org) or null",
  "botnet_name": "string or null",
  "method": "string or null",
  "port": "integer or null",
  "confidence": 1-100,
  "summary": "One sentence summary."
}`, keywordList, chunkInfo, content)
}

// extractJSON extracts JSON from response that may contain markdown code blocks
func extractJSON(text string) string {
	// Try to find JSON in markdown code blocks
	start := strings.Index(text, "```json")
	if start != -1 {
		start += 7
		end := strings.Index(text[start:], "```")
		if end != -1 {
			return strings.TrimSpace(text[start : start+end])
		}
	}

	// Try to find plain JSON object
	start = strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start == -1 || end == -1 || start >= end {
		return text
	}

	return strings.TrimSpace(text[start : end+1])
}

// assessThreatLevel assigns threat level based on category
func assessThreatLevel(category string) string {
	high := []string{"DDoS", "Ransomware", "Botnet", "Malware"}
	for _, h := range high {
		if strings.EqualFold(category, h) {
			return "high"
		}
	}

	medium := []string{"Phishing", "Leak", "Market"}
	for _, m := range medium {
		if strings.EqualFold(category, m) {
			return "medium"
		}
	}

	return "low"
}

// min returns the minimum of two integers
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
