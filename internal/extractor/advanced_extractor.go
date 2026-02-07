package extractor

import (
	"context"
	"log"
	"strings"
	"time"
)

// AdvancedExtractor combines hard (regex) and soft (LLM) extraction
type AdvancedExtractor struct {
	llmProvider LLMProvider
	enableLLM   bool
}

// NewAdvancedExtractor creates a new advanced extractor with optional LLM support
func NewAdvancedExtractor(llmProvider LLMProvider) *AdvancedExtractor {
	return &AdvancedExtractor{
		llmProvider: llmProvider,
		enableLLM:   llmProvider != nil,
	}
}

// ExtractFromHTML performs comprehensive extraction from HTML content
func (ae *AdvancedExtractor) ExtractFromHTML(ctx context.Context, html, url string) (*ExtractedData, error) {
	log.Printf("Starting advanced extraction for URL: %s", truncateURL(url, 50))

	// Step 1: Convert HTML to Markdown for better LLM analysis
	markdown, err := HTMLToMarkdown(html)
	if err != nil {
		log.Printf("  Warning: Failed to convert HTML to Markdown: %v (using raw HTML)", err)
		markdown = html
	}

	// Step 2: Extract hard indicators from markdown
	log.Printf("  Extracting hard indicators...")
	hardIOCs := ExtractHardIndicators(markdown)
	log.Printf("  ✓ Found %d hard indicators", hardIOCs.Count())

	// Step 3: Determine if LLM analysis should run
	var threatIntel *ThreatIntel
	if ae.enableLLM && ShouldTriggerLLMAnalysis(markdown, &hardIOCs) {
		log.Printf("  Triggering LLM analysis (%s)...", ae.llmProvider.Name())

		// Create context with timeout for LLM call
		llmCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()

		intel, err := ae.llmProvider.Analyze(llmCtx, markdown)
		if err != nil {
			log.Printf("  Warning: LLM analysis failed: %v", err)
		} else {
			threatIntel = intel
			log.Printf("  ✓ LLM extracted: category=%s, confidence=%d", intel.Category, intel.Confidence)
		}
	} else {
		if !ae.enableLLM {
			log.Printf("  Skipped LLM analysis (disabled)")
		} else {
			log.Printf("  Skipped LLM analysis (no triggers)")
		}
	}

	// Step 4: Build extracted data structure
	extracted := &ExtractedData{
		ExtractedAt: time.Now(),
		SourceFile:  url,
		HardIOCs:    &hardIOCs,
		ThreatIntel: threatIntel,
		Threads:     make([]ThreadIntel, 0),
	}

	// If we have meaningful data, create a thread entry
	if hardIOCs.HasAnyIndicators() || threatIntel != nil {
		thread := ThreadIntel{
			ThreadTitle:    extractTitle(markdown),
			ThreadURL:      url,
			HardIOCs:       &hardIOCs,
			ThreatIntel:    threatIntel,
			Classification: classifyFromIntel(threatIntel),
			ThreatLevel:    assessThreatFromIntel(threatIntel, &hardIOCs),
		}

		extracted.Threads = append(extracted.Threads, thread)
	}

	log.Printf("✓ Advanced extraction complete for %s", truncateURL(url, 50))
	return extracted, nil
}

// ExtractFromText performs extraction from plain text (already translated)
func (ae *AdvancedExtractor) ExtractFromText(ctx context.Context, text, identifier string) (*ExtractedData, error) {
	log.Printf("Starting extraction from text: %s", identifier)

	// Step 1: Extract hard indicators
	hardIOCs := ExtractHardIndicators(text)
	log.Printf("  ✓ Found %d hard indicators", hardIOCs.Count())

	// Step 2: LLM analysis if triggered
	var threatIntel *ThreatIntel
	if ae.enableLLM && ShouldTriggerLLMAnalysis(text, &hardIOCs) {
		log.Printf("  Triggering LLM analysis...")

		llmCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()

		intel, err := ae.llmProvider.Analyze(llmCtx, text)
		if err != nil {
			log.Printf("  Warning: LLM analysis failed: %v", err)
		} else {
			threatIntel = intel
			log.Printf("  ✓ LLM extracted: category=%s", intel.Category)
		}
	}

	extracted := &ExtractedData{
		ExtractedAt: time.Now(),
		SourceFile:  identifier,
		HardIOCs:    &hardIOCs,
		ThreatIntel: threatIntel,
		Threads:     make([]ThreadIntel, 0),
	}

	return extracted, nil
}

// BatchExtractFromHTML processes multiple HTML documents in batch
func (ae *AdvancedExtractor) BatchExtractFromHTML(ctx context.Context, htmlDocs map[string]string) ([]*ExtractedData, error) {
	results := make([]*ExtractedData, 0, len(htmlDocs))

	for url, html := range htmlDocs {
		extracted, err := ae.ExtractFromHTML(ctx, html, url)
		if err != nil {
			log.Printf("  Error extracting from %s: %v", url, err)
			continue
		}
		results = append(results, extracted)
	}

	return results, nil
}

// Helper functions

func extractTitle(markdown string) string {
	// Try to extract first header or first line
	lines := strings.Split(markdown, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// Remove markdown header markers
		line = strings.TrimPrefix(line, "#")
		line = strings.TrimSpace(line)
		if len(line) > 0 {
			if len(line) > 100 {
				return line[:100] + "..."
			}
			return line
		}
	}
	return "Untitled"
}

func classifyFromIntel(intel *ThreatIntel) []string {
	if intel == nil {
		return []string{}
	}

	classifications := make([]string, 0)

	category := strings.ToLower(intel.Category)
	switch category {
	case "ddos":
		classifications = append(classifications, "ddos-service")
	case "botnet":
		classifications = append(classifications, "botnet")
	case "ransomware":
		classifications = append(classifications, "ransomware")
	case "leak":
		classifications = append(classifications, "data-leak")
	case "market":
		classifications = append(classifications, "marketplace")
	}

	// Add intent-based classification
	intent := strings.ToLower(intel.Intent)
	if strings.Contains(intent, "selling") || strings.Contains(intent, "advertising") {
		classifications = append(classifications, "commercial-service")
	} else if strings.Contains(intent, "recruiting") {
		classifications = append(classifications, "recruitment")
	} else if strings.Contains(intent, "attacking") {
		classifications = append(classifications, "active-threat")
	}

	return classifications
}

func assessThreatFromIntel(intel *ThreatIntel, hardIOCs *HardIOCs) string {
	// Default to low
	threatLevel := "low"

	// Assess based on LLM intel
	if intel != nil {
		if intel.Confidence >= 8 {
			threatLevel = "high"
		} else if intel.Confidence >= 5 {
			threatLevel = "medium"
		}

		// Escalate if active attack mentioned
		if strings.Contains(strings.ToLower(intel.Intent), "attacking") {
			threatLevel = "high"
		}

		// Escalate if specific target mentioned
		if intel.Target != "" && intel.Target != "null" {
			if threatLevel == "low" {
				threatLevel = "medium"
			}
		}
	}

	// Escalate based on hard IOCs
	if hardIOCs != nil && hardIOCs.Count() >= 5 {
		if threatLevel == "low" {
			threatLevel = "medium"
		}
	}

	return threatLevel
}

func truncateURL(url string, maxLen int) string {
	if len(url) <= maxLen {
		return url
	}
	return url[:maxLen] + "..."
}

// QuickAnalysis provides a simplified analysis for quick assessment
type QuickAnalysis struct {
	HasHardIOCs       bool   `json:"has_hard_iocs"`
	IOCCount          int    `json:"ioc_count"`
	ThreatCategory    string `json:"threat_category"`
	ThreatLevel       string `json:"threat_level"`
	Confidence        int    `json:"confidence"`
	ShouldInvestigate bool   `json:"should_investigate"`
}

// PerformQuickAnalysis does a fast assessment without full extraction
func (ae *AdvancedExtractor) PerformQuickAnalysis(text string) *QuickAnalysis {
	hardIOCs := ExtractHardIndicators(text)

	analysis := &QuickAnalysis{
		HasHardIOCs:    hardIOCs.HasAnyIndicators(),
		IOCCount:       hardIOCs.Count(),
		ThreatCategory: "Unknown",
		ThreatLevel:    "low",
		Confidence:     0,
	}

	// Check for threat keywords
	textLower := strings.ToLower(text)
	if strings.Contains(textLower, "ddos") || strings.Contains(textLower, "flood") {
		analysis.ThreatCategory = "DDoS"
		analysis.ThreatLevel = "medium"
	}
	if strings.Contains(textLower, "ransomware") {
		analysis.ThreatCategory = "Ransomware"
		analysis.ThreatLevel = "high"
	}
	if strings.Contains(textLower, "botnet") {
		analysis.ThreatCategory = "Botnet"
		analysis.ThreatLevel = "high"
	}

	// Determine if should investigate
	analysis.ShouldInvestigate = analysis.HasHardIOCs ||
		analysis.ThreatLevel == "high" ||
		analysis.ThreatCategory != "Unknown"

	return analysis
}
