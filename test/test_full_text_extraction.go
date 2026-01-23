package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/llmparser"
)

func main() {
	// Read test.html
	htmlContent, err := os.ReadFile("test.html")
	if err != nil {
		fmt.Printf("Error reading test.html: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("═══════════════════════════════════════════════════════════════════")
	fmt.Println("TEST: HTML TEXT EXTRACTION & FULL TEXT LLM PARSING")
	fmt.Println("═══════════════════════════════════════════════════════════════════")

	// Step 1: Extract text from HTML
	fmt.Println("\n[1] EXTRACTING TEXT FROM HTML")
	fmt.Printf("HTML size: %d bytes\n", len(htmlContent))

	text := llmparser.ExtractText(string(htmlContent))
	fmt.Printf("Extracted text size: %d characters\n", len(text))
	fmt.Printf("Text preview (first 500 chars):\n%s\n\n", text[:min(500, len(text))])

	// Step 2: Show truncated version (current behavior)
	fmt.Println("[2] CURRENT BEHAVIOR (1,200 char limit)")
	const maxTokens = 300
	truncatedText := text
	if len(truncatedText) > maxTokens*4 {
		truncatedText = truncatedText[:maxTokens*4] + "..."
	}
	fmt.Printf("Truncated to: %d characters\n", len(truncatedText))
	fmt.Printf("Truncated text preview:\n%s\n\n", truncatedText)

	// Step 3: Test with full text to LLM
	fmt.Println("[3] TESTING FULL TEXT WITH LLM (no truncation)")
	fmt.Printf("Full text: %d characters\n", len(text))
	fmt.Printf("Sending to LLM...\n")

	ollamaURL := os.Getenv("OLLAMA_URL")
	if ollamaURL == "" {
		ollamaURL = "http://localhost:11434"
	}

	response, err := queryLLM(ollamaURL, text)
	if err != nil {
		fmt.Printf("Error querying LLM: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("\n[4] LLM RESPONSE (Full Text)")
	fmt.Println("───────────────────────────────────────────────────────────────────")
	fmt.Printf("Raw response length: %d chars\n", len(response))
	if len(response) > 1000 {
		fmt.Printf("First 1000 chars:\n%s\n\n", response[:1000])
	} else {
		fmt.Println(response)
	}

	// Step 4: Compare with truncated version
	fmt.Println("\n[5] TESTING TRUNCATED TEXT WITH LLM (current behavior)")
	fmt.Printf("Truncated text: %d characters\n", len(truncatedText))
	fmt.Printf("Sending to LLM...\n")

	response2, err := queryLLM(ollamaURL, truncatedText)
	if err != nil {
		fmt.Printf("Error querying LLM: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("\n[6] LLM RESPONSE (Truncated Text)")
	fmt.Println("───────────────────────────────────────────────────────────────────")
	fmt.Println(response2)

	// Step 5: Compare results
	fmt.Println("\n[7] COMPARISON")
	fmt.Println("───────────────────────────────────────────────────────────────────")
	compareResponses(response, response2)
}

func queryLLM(ollamaURL, text string) (string, error) {
	promptTemplate, _ := llmparser.GetPrompt("v5_enhanced")
	prompt := fmt.Sprintf(promptTemplate, text)

	fmt.Printf("Prompt sent to LLM: %d characters\n", len(prompt))
	fmt.Printf("  - Instructions: ~1800 chars\n")
	fmt.Printf("  - Content text: %d chars\n", len(text))
	fmt.Printf("  - Total: %d chars\n\n", len(prompt))

	// Check if Ollama is running
	client := &http.Client{
		Timeout: 600 * time.Second,
		Transport: &http.Transport{
			Dial: (&net.Dialer{
				Timeout: 5 * time.Second,
			}).Dial,
		},
	}

	// Test connection first
	fmt.Printf("Checking Ollama connection at %s...\n", ollamaURL)
	testReq, _ := http.NewRequest("GET", ollamaURL+"/api/tags", nil)
	testResp, err := client.Do(testReq)
	if err != nil {
		return "", fmt.Errorf("Ollama not responding at %s: %v", ollamaURL, err)
	}
	defer testResp.Body.Close()
	fmt.Println("✓ Ollama is running\n")

	reqBody := map[string]interface{}{
		"model":  "qwen2.5:1.5b",
		"prompt": prompt,
		"stream": false,
	}

	jsonData, _ := json.Marshal(reqBody)

	startTime := time.Now()
	req, _ := http.NewRequest("POST", ollamaURL+"/api/generate", bytes.NewReader(jsonData))
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("Ollama error %d: %s", resp.StatusCode, body)
	}

	var ollamaResp struct {
		Response string `json:"response"`
	}
	json.NewDecoder(resp.Body).Decode(&ollamaResp)

	duration := time.Since(startTime)
	fmt.Printf("✓ LLM response received in %v\n\n", duration)

	return ollamaResp.Response, nil
}

func compareResponses(fullResponse, truncatedResponse string) {
	// Parse both responses
	var fullData struct {
		ThreadTitle string   `json:"thread_title"`
		Threat      string   `json:"threat_level"`
		Content     string   `json:"content"`
		Contacts    []string `json:"contacts"`
		Tags        []string `json:"tags"`
	}

	var truncData struct {
		ThreadTitle string   `json:"thread_title"`
		Threat      string   `json:"threat_level"`
		Content     string   `json:"content"`
		Contacts    []string `json:"contacts"`
		Tags        []string `json:"tags"`
	}

	json.Unmarshal([]byte(extractJSON(fullResponse)), &fullData)
	json.Unmarshal([]byte(extractJSON(truncatedResponse)), &truncData)

	fmt.Printf("Full text result:\n")
	fmt.Printf("  Title: %s\n", fullData.ThreadTitle)
	fmt.Printf("  Threat level: %s\n", fullData.Threat)
	fmt.Printf("  Contacts: %d found\n", len(fullData.Contacts))
	fmt.Printf("  Tags: %v\n", fullData.Tags)

	fmt.Printf("\nTruncated text result:\n")
	fmt.Printf("  Title: %s\n", truncData.ThreadTitle)
	fmt.Printf("  Threat level: %s\n", truncData.Threat)
	fmt.Printf("  Contacts: %d found\n", len(truncData.Contacts))
	fmt.Printf("  Tags: %v\n", truncData.Tags)

	fmt.Printf("\nDifferences:\n")
	if fullData.Threat != truncData.Threat {
		fmt.Printf("  ✗ Threat level differs: '%s' vs '%s'\n", fullData.Threat, truncData.Threat)
	} else {
		fmt.Printf("  ✓ Threat level same: %s\n", fullData.Threat)
	}

	if len(fullData.Contacts) != len(truncData.Contacts) {
		fmt.Printf("  ✗ Contacts found differs: %d vs %d\n", len(fullData.Contacts), len(truncData.Contacts))
	} else {
		fmt.Printf("  ✓ Contacts found same: %d\n", len(fullData.Contacts))
	}
}

func extractJSON(text string) string {
	start := -1
	end := -1

	// Find first { and last }
	for i := 0; i < len(text); i++ {
		if text[i] == '{' && start == -1 {
			start = i
		}
		if text[i] == '}' {
			end = i + 1
		}
	}

	if start == -1 || end == -1 {
		return "{}"
	}

	return text[start:end]
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
