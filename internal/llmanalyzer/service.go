package llmanalyzer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Service struct {
	ollamaURL    string
	ollamaModel  string
	httpClient   *http.Client
}

func NewService() *Service {
	ollamaURL := os.Getenv("OLLAMA_URL")
	if ollamaURL == "" {
		ollamaURL = "http://ollama:11434"
	}
	
	ollamaModel := os.Getenv("OLLAMA_MODEL")
	if ollamaModel == "" {
		ollamaModel = "phi3:mini" // Default to phi3:mini for efficiency
	}
	
	return &Service{
		ollamaURL:   ollamaURL,
		ollamaModel: ollamaModel,
		httpClient: &http.Client{
			Timeout: 120 * time.Second,
		},
	}
}

func (s *Service) Run() error {
	extractedDir := "data/extracted"
	
	// Find the latest extracted file
	files, err := os.ReadDir(extractedDir)
	if err != nil {
		return fmt.Errorf("failed to read extracted directory: %w", err)
	}
	
	var latestFile string
	var latestTime time.Time
	
	for _, file := range files {
		if file.IsDir() || !strings.HasPrefix(file.Name(), "extracted_") {
			continue
		}
		
		info, err := file.Info()
		if err != nil {
			continue
		}
		
		if info.ModTime().After(latestTime) {
			latestTime = info.ModTime()
			latestFile = file.Name()
		}
	}
	
	if latestFile == "" {
		return fmt.Errorf("no extracted files found")
	}
	
	extractedPath := filepath.Join(extractedDir, latestFile)
	
	log.Printf("Processing file: %s", extractedPath)
	
	data, err := os.ReadFile(extractedPath)
	if err != nil {
		return fmt.Errorf("failed to read extracted file: %w", err)
	}
	
	var input Input
	if err := json.Unmarshal(data, &input); err != nil {
		return fmt.Errorf("failed to parse extracted file: %w", err)
	}
	
	// Wait for Ollama to be ready
	if err := s.waitForOllama(); err != nil {
		return fmt.Errorf("Ollama not available: %w", err)
	}
	
	// Analyze each thread with LLM
	output := Output{
		AnalyzedAt: time.Now().UTC().Format(time.RFC3339),
		SourceFile: latestFile,
		Threads:    make([]EnrichedThread, 0, len(input.Threads)),
	}
	
	for i, thread := range input.Threads {
		log.Printf("Analyzing thread %d/%d: %s", i+1, len(input.Threads), thread.ThreadTitle)
		
		analysis, err := s.analyzeThread(thread)
		if err != nil {
			log.Printf("Warning: failed to analyze thread: %v", err)
			// Continue with empty analysis rather than failing
			analysis = LLMAnalysis{
				IntentAnalysis: "Analysis failed",
				ConfidenceScore: 0.0,
			}
		}
		
		enrichedThread := EnrichedThread{
			ThreadTitle:     thread.ThreadTitle,
			ServiceProvider: thread.ServiceProvider,
			SupportingPosts: thread.SupportingPosts,
			ThreatLevel:     thread.ThreatLevel,
			Classification:  thread.Classification,
			LLMAnalysis:     analysis,
		}
		
		output.Threads = append(output.Threads, enrichedThread)
	}
	
	// Save the enriched output
	timestamp := time.Now().UTC().Format("20060102150405")
	outputPath := filepath.Join("data/analyzed", fmt.Sprintf("analyzed_%s.json", timestamp))
	
	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		return fmt.Errorf("failed to create analyzed directory: %w", err)
	}
	
	outputData, err := json.MarshalIndent(output, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal output: %w", err)
	}
	
	if err := os.WriteFile(outputPath, outputData, 0644); err != nil {
		return fmt.Errorf("failed to write output file: %w", err)
	}
	
	log.Printf("Analysis saved to: %s", outputPath)
	return nil
}

func (s *Service) waitForOllama() error {
	maxRetries := 30
	for i := 0; i < maxRetries; i++ {
		resp, err := s.httpClient.Get(s.ollamaURL + "/api/tags")
		if err == nil && resp.StatusCode == 200 {
			resp.Body.Close()
			log.Println("Ollama is ready")
			return nil
		}
		if resp != nil {
			resp.Body.Close()
		}
		log.Printf("Waiting for Ollama... (attempt %d/%d)", i+1, maxRetries)
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("Ollama did not become ready in time")
}

func (s *Service) analyzeThread(thread Thread) (LLMAnalysis, error) {
	prompt := s.buildPrompt(thread)
	
	reqBody := OllamaRequest{
		Model:  s.ollamaModel,
		Prompt: prompt,
		Stream: false,
		Format: "json",
	}
	
	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return LLMAnalysis{}, fmt.Errorf("failed to marshal request: %w", err)
	}
	
	resp, err := s.httpClient.Post(
		s.ollamaURL+"/api/generate",
		"application/json",
		bytes.NewBuffer(jsonData),
	)
	if err != nil {
		return LLMAnalysis{}, fmt.Errorf("failed to call Ollama: %w", err)
	}
	defer resp.Body.Close()
	
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return LLMAnalysis{}, fmt.Errorf("Ollama returned status %d: %s", resp.StatusCode, string(body))
	}
	
	var ollamaResp OllamaResponse
	if err := json.NewDecoder(resp.Body).Decode(&ollamaResp); err != nil {
		return LLMAnalysis{}, fmt.Errorf("failed to decode Ollama response: %w", err)
	}
	
	// Parse the LLM response
	var analysis LLMAnalysis
	if err := json.Unmarshal([]byte(ollamaResp.Response), &analysis); err != nil {
		// If JSON parsing fails, create a basic analysis
		return LLMAnalysis{
			IntentAnalysis:  ollamaResp.Response,
			ConfidenceScore: 0.5,
		}, nil
	}
	
	return analysis, nil
}

func (s *Service) buildPrompt(thread Thread) string {
	threadJSON, _ := json.MarshalIndent(thread, "", "  ")
	
	return fmt.Sprintf(`You are a cybersecurity threat intelligence analyst. Analyze the following dark web marketplace thread and provide detailed insights that cannot be extracted through regex patterns.

Thread Data:
%s

Analyze the following aspects and respond with a JSON object:
1. intent_analysis: What is the true intent behind this thread? Is it legitimate, a scam, or something else?
2. trust_indicators: List any indicators that suggest this is a trustworthy service provider (positive reviews, reputation, etc.)
3. red_flags: List any suspicious elements, inconsistencies, or warning signs
4. communication_style: Describe the communication style (professional, aggressive, careless, etc.)
5. implied_capabilities: What capabilities or resources does the provider imply they have?
6. network_indicators: Any mentions of infrastructure, networks, or technical capabilities
7. ttps_identified: Tactics, Techniques, and Procedures that can be identified
8. confidence_score: Your confidence in your analysis (0.0 to 1.0)
9. recommended_actions: What actions should security teams take based on this intelligence?

Respond ONLY with valid JSON matching this structure:
{
  "intent_analysis": "string",
  "trust_indicators": ["string"],
  "red_flags": ["string"],
  "communication_style": "string",
  "implied_capabilities": ["string"],
  "network_indicators": ["string"],
  "ttps_identified": ["string"],
  "confidence_score": 0.0,
  "recommended_actions": ["string"]
}`, string(threadJSON))
}
