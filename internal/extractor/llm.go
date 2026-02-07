package extractor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// ThreatIntel represents extracted threat intelligence with DDoS/Botnet specifics
type ThreatIntel struct {
	// General Info
	Category string `json:"category"` // "DDoS", "Ransomware", "Leak", "Market", "Botnet", "Unknown"
	Actor    string `json:"actor"`    // Group name or User alias
	Intent   string `json:"intent"`   // "Selling", "Recruiting", "Attacking", "Advertising"
	Price    string `json:"price"`    // e.g., "$50/month", "Lifetime", "Free"

	// DDoS & Botnet Specifics
	Target     string `json:"target"`      // Domain, IP, or Org being attacked
	BotnetName string `json:"botnet_name"` // e.g., "Mirai", "Qbot", "Custom"
	Method     string `json:"method"`      // e.g., "UDP Flood", "HTTP-GET", "SYN Flood", "Bypass"
	Port       string `json:"port"`        // e.g., "80", "443", "53", "Multiple"

	Confidence int `json:"confidence"` // 1-10 (how confident is the extraction)
}

// LLMProvider is the universal interface for threat analysis
type LLMProvider interface {
	Analyze(ctx context.Context, text string) (*ThreatIntel, error)
	Name() string
}

// LLMConfig holds configuration for LLM providers
type LLMConfig struct {
	Backend string // "ollama", "gemini", "openrouter"

	// Ollama
	OllamaURL   string
	OllamaModel string

	// Gemini
	GeminiAPIKey string
	GeminiModel  string

	// OpenRouter
	OpenRouterKey   string
	OpenRouterModel string
}

// NewLLMProvider creates the appropriate LLM provider based on config
func NewLLMProvider(cfg LLMConfig) (LLMProvider, error) {
	switch strings.ToLower(cfg.Backend) {
	case "ollama":
		return NewOllamaProvider(cfg.OllamaURL, cfg.OllamaModel)
	case "gemini":
		return NewGeminiProvider(cfg.GeminiAPIKey, cfg.GeminiModel)
	case "openrouter":
		return NewOpenRouterProvider(cfg.OpenRouterKey, cfg.OpenRouterModel)
	default:
		return nil, fmt.Errorf("unsupported LLM backend: %s", cfg.Backend)
	}
}

// LoadLLMConfigFromEnv loads configuration from environment variables
func LoadLLMConfigFromEnv() LLMConfig {
	return LLMConfig{
		Backend:         getEnvOrDefault("LLM_BACKEND", "ollama"),
		OllamaURL:       getEnvOrDefault("OLLAMA_URL", "http://ollama:11434"),
		OllamaModel:     getEnvOrDefault("OLLAMA_MODEL", "llama3.2:3b"),
		GeminiAPIKey:    os.Getenv("GEMINI_API_KEY"),
		GeminiModel:     getEnvOrDefault("GEMINI_MODEL", "gemini-2.0-flash-exp"),
		OpenRouterKey:   os.Getenv("OPENROUTER_API_KEY"),
		OpenRouterModel: getEnvOrDefault("OPENROUTER_MODEL", "meta-llama/llama-3.1-8b-instruct"),
	}
}

func getEnvOrDefault(key, defaultValue string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultValue
}

// ShouldTriggerLLMAnalysis determines if LLM analysis should run
func ShouldTriggerLLMAnalysis(text string, hardIOCs *HardIOCs) bool {
	// Trigger if hard indicators found
	if hardIOCs != nil && hardIOCs.HasAnyIndicators() {
		return true
	}

	// Trigger if DDoS/Botnet keywords present
	textLower := strings.ToLower(text)
	keywords := []string{
		"ddos", "booter", "stresser", "mirai", "flood",
		"layer7", "layer 7", "l7", "amplification",
		"botnet", "c2", "command and control", "zombie",
		"syn flood", "udp flood", "http flood",
		"attack", "атака", "ддос",
	}

	for _, keyword := range keywords {
		if strings.Contains(textLower, keyword) {
			return true
		}
	}

	return false
}

// ===========================
// Ollama Provider
// ===========================

// OllamaProvider implements LLM analysis using Ollama
type OllamaProvider struct {
	baseURL    string
	model      string
	httpClient *http.Client
}

// NewOllamaProvider creates a new Ollama provider
func NewOllamaProvider(baseURL, model string) (*OllamaProvider, error) {
	if baseURL == "" {
		baseURL = "http://localhost:11434"
	}
	if model == "" {
		model = "llama3.2:3b"
	}

	return &OllamaProvider{
		baseURL:    baseURL,
		model:      model,
		httpClient: &http.Client{Timeout: 60 * time.Second},
	}, nil
}

func (o *OllamaProvider) Name() string {
	return fmt.Sprintf("Ollama (%s)", o.model)
}

func (o *OllamaProvider) Analyze(ctx context.Context, text string) (*ThreatIntel, error) {
	prompt := buildThreatAnalysisPrompt(text)

	// Ollama API request structure
	reqBody := map[string]interface{}{
		"model":  o.model,
		"prompt": prompt,
		"stream": false,
		"format": "json",
		"options": map[string]interface{}{
			"temperature": 0.1, // Low temperature for consistent extraction
			"num_predict": 512,
		},
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", o.baseURL+"/api/generate", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := o.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to call Ollama API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ollama API error (status %d): %s", resp.StatusCode, string(body))
	}

	var ollamaResp struct {
		Response string `json:"response"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&ollamaResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	// Parse the JSON response
	var intel ThreatIntel
	if err := json.Unmarshal([]byte(ollamaResp.Response), &intel); err != nil {
		return nil, fmt.Errorf("failed to parse threat intel JSON: %w", err)
	}

	return &intel, nil
}

// ===========================
// Gemini Provider
// ===========================

// GeminiProvider implements LLM analysis using Google Gemini
type GeminiProvider struct {
	apiKey     string
	model      string
	httpClient *http.Client
}

// NewGeminiProvider creates a new Gemini provider
func NewGeminiProvider(apiKey, model string) (*GeminiProvider, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("GEMINI_API_KEY is required")
	}
	if model == "" {
		model = "gemini-2.0-flash-exp"
	}

	return &GeminiProvider{
		apiKey:     apiKey,
		model:      model,
		httpClient: &http.Client{Timeout: 60 * time.Second},
	}, nil
}

func (g *GeminiProvider) Name() string {
	return fmt.Sprintf("Gemini (%s)", g.model)
}

func (g *GeminiProvider) Analyze(ctx context.Context, text string) (*ThreatIntel, error) {
	prompt := buildThreatAnalysisPrompt(text)

	// Gemini REST API request
	url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s",
		g.model, g.apiKey)

	reqBody := map[string]interface{}{
		"contents": []map[string]interface{}{
			{
				"parts": []map[string]string{
					{"text": prompt},
				},
			},
		},
		"generationConfig": map[string]interface{}{
			"temperature":      0.1,
			"maxOutputTokens":  512,
			"responseMimeType": "application/json",
		},
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := g.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to call Gemini API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("gemini API error (status %d): %s", resp.StatusCode, string(body))
	}

	var geminiResp struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&geminiResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	if len(geminiResp.Candidates) == 0 || len(geminiResp.Candidates[0].Content.Parts) == 0 {
		return nil, fmt.Errorf("no content in Gemini response")
	}

	responseText := geminiResp.Candidates[0].Content.Parts[0].Text

	// Parse the JSON response
	var intel ThreatIntel
	if err := json.Unmarshal([]byte(responseText), &intel); err != nil {
		return nil, fmt.Errorf("failed to parse threat intel JSON: %w", err)
	}

	return &intel, nil
}

// ===========================
// OpenRouter Provider
// ===========================

// OpenRouterProvider implements LLM analysis using OpenRouter
type OpenRouterProvider struct {
	apiKey     string
	model      string
	httpClient *http.Client
}

// NewOpenRouterProvider creates a new OpenRouter provider
func NewOpenRouterProvider(apiKey, model string) (*OpenRouterProvider, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("OPENROUTER_API_KEY is required")
	}
	if model == "" {
		model = "meta-llama/llama-3.1-8b-instruct"
	}

	return &OpenRouterProvider{
		apiKey:     apiKey,
		model:      model,
		httpClient: &http.Client{Timeout: 60 * time.Second},
	}, nil
}

func (o *OpenRouterProvider) Name() string {
	return fmt.Sprintf("OpenRouter (%s)", o.model)
}

func (o *OpenRouterProvider) Analyze(ctx context.Context, text string) (*ThreatIntel, error) {
	prompt := buildThreatAnalysisPrompt(text)

	// OpenRouter uses OpenAI-compatible API
	reqBody := map[string]interface{}{
		"model": o.model,
		"messages": []map[string]string{
			{
				"role":    "user",
				"content": prompt,
			},
		},
		"temperature":     0.1,
		"max_tokens":      512,
		"response_format": map[string]string{"type": "json_object"},
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", "https://openrouter.ai/api/v1/chat/completions", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+o.apiKey)
	req.Header.Set("HTTP-Referer", "https://github.com/kyree/darkweb-intel-pipeline")

	resp, err := o.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to call OpenRouter API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("openRouter API error (status %d): %s", resp.StatusCode, string(body))
	}

	var openRouterResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&openRouterResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	if len(openRouterResp.Choices) == 0 {
		return nil, fmt.Errorf("no choices in OpenRouter response")
	}

	responseText := openRouterResp.Choices[0].Message.Content

	// Parse the JSON response
	var intel ThreatIntel
	if err := json.Unmarshal([]byte(responseText), &intel); err != nil {
		return nil, fmt.Errorf("failed to parse threat intel JSON: %w", err)
	}

	return &intel, nil
}

// ===========================
// Shared Utilities
// ===========================

// buildThreatAnalysisPrompt creates the standardized prompt for all providers
func buildThreatAnalysisPrompt(text string) string {
	const systemPrompt = `You are a Cyber Threat Intelligence Analyst specializing in dark web analysis.

Analyze the following text and extract threat intelligence. Focus especially on:
- DDoS services and attacks (targets, methods, botnets, ports)
- Botnet activity and infrastructure
- Service advertisements (actors, pricing, intent)
- Technical indicators

Return ONLY valid JSON matching this exact schema (use null or empty string for missing fields):

{
  "category": "DDoS|Ransomware|Leak|Market|Botnet|Unknown",
  "actor": "group name or username",
  "intent": "Selling|Recruiting|Attacking|Advertising|Unknown",
  "price": "price with currency if mentioned",
  "target": "domain, IP, or organization being targeted",
  "botnet_name": "name of botnet (e.g., Mirai, Qbot)",
  "method": "attack method (e.g., UDP Flood, HTTP-GET, SYN Flood)",
  "port": "targeted port(s) (e.g., 80, 443, 53)",
  "confidence": 1-10
}

Text to analyze:
%s`

	// Truncate text if too long (keep first 4000 chars for context)
	if len(text) > 4000 {
		text = text[:4000] + "... [truncated]"
	}

	return fmt.Sprintf(systemPrompt, text)
}
