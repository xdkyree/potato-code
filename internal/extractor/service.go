package extractor

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/translator"
)

// Service handles extraction of intelligence from translated posts
type Service struct{}

// NewService creates a new extraction service
func NewService() *Service {
	return &Service{}
}

// ExtractFromFile processes a translated JSON file and extracts intelligence
func (s *Service) ExtractFromFile(inputPath string) (*ExtractedData, error) {
	// Read input file
	data, err := os.ReadFile(inputPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read input file: %w", err)
	}

	// Parse JSON
	var translated translator.TranslatedData
	if err := json.Unmarshal(data, &translated); err != nil {
		return nil, fmt.Errorf("failed to parse JSON: %w", err)
	}

	log.Printf("Extracting from file: %s (%d threads)", filepath.Base(inputPath), len(translated.Threads))
	return s.ExtractFromTranslatedData(&translated, filepath.Base(inputPath)), nil
}

// ExtractFromTranslatedData processes translated data and extracts intelligence
func (s *Service) ExtractFromTranslatedData(translated *translator.TranslatedData, sourceIdentifier string) *ExtractedData {
	// Create extracted data structure
	extracted := &ExtractedData{
		ExtractedAt: time.Now(),
		SourceFile:  sourceIdentifier,
		Threads:     make([]ThreadIntel, 0),
	}

	// Process each thread
	for i, thread := range translated.Threads {
		if len(thread.Posts) == 0 {
			continue // Skip empty threads
		}

		log.Printf("  [%d/%d] Analyzing thread: %s", i+1, len(translated.Threads), truncate(thread.TitleTranslated, 50))
		
		threadIntel := s.extractThreadIntelligence(thread)
		if threadIntel.ServiceProvider != nil || len(threadIntel.SupportingPosts) > 0 {
			extracted.Threads = append(extracted.Threads, threadIntel)
		}
	}

	log.Printf("✓ Extracted intelligence from %d threads", len(extracted.Threads))
	return extracted
}

// extractThreadIntelligence analyzes a thread to identify service providers and supporting context
func (s *Service) extractThreadIntelligence(thread translator.TranslatedThread) ThreadIntel {
	intel := ThreadIntel{
		ThreadTitle: thread.TitleTranslated,
	}

	// Classify the thread based on title and content
	intel.Classification = classifyThread(thread)
	intel.ThreatLevel = assessThreatLevel(thread)

	// Analyze posts to find the service provider (usually first post with pricing/contacts)
	var potentialProviders []struct {
		post  translator.TranslatedPost
		score int
	}

	for _, post := range thread.Posts {
		combinedText := post.Text + "\n" + post.TextTranslated
		
		score := 0
		contacts := ExtractContacts(combinedText)
		pricing := ExtractPricing(combinedText)
		keywords := ExtractKeywords(combinedText)
		capabilities := ExtractCapabilities(combinedText)

		// Score posts based on indicators of being a service advertisement
		score += len(contacts) * 10       // Contacts are strong indicator
		score += len(pricing) * 8         // Pricing info is strong indicator
		score += len(capabilities) * 2    // Capabilities mentioned
		if post.Order == 1 {
			score += 15 // First post usually the main ad
		}
		if len(combinedText) > 500 {
			score += 5 // Longer posts more likely to be advertisements
		}

		if score >= 10 { // Threshold for potential service provider
			potentialProviders = append(potentialProviders, struct {
				post  translator.TranslatedPost
				score int
			}{post, score})
		} else if len(contacts) > 0 || len(keywords) > 0 {
			// Lower-scoring posts are supporting posts
			supportPost := SupportingPost{
				Author:   post.Author,
				PostID:   post.ID,
				Type:     categorizePost(combinedText),
				Sentiment: analyzeSentiment(combinedText),
				Contacts: contacts,
			}
			intel.SupportingPosts = append(intel.SupportingPosts, supportPost)
		}
	}

	// Identify the main service provider (highest score)
	if len(potentialProviders) > 0 {
		// Sort by score descending
		bestProvider := potentialProviders[0]
		for _, p := range potentialProviders[1:] {
			if p.score > bestProvider.score {
				bestProvider = p
			}
		}

		post := bestProvider.post
		combinedText := post.Text + "\n" + post.TextTranslated

		intel.ServiceProvider = &ServiceProvider{
			Author:     post.Author,
			PostID:     post.ID,
			Contacts:   ExtractContacts(combinedText),
			Pricing:    ExtractPricing(combinedText),
			Services:   ExtractKeywords(combinedText),
			Targets:    ExtractCapabilities(combinedText),
			PostCount:  countAuthorPosts(thread, post.Author),
			Confidence: calculateConfidence(bestProvider.score),
		}
	}

	return intel
}

// Helper functions

func classifyThread(thread translator.TranslatedThread) []string {
	title := strings.ToLower(thread.TitleTranslated)
	var classes []string

	classifications := map[string][]string{
		"ddos-service":    {"ddos", "dos attack", "denial of service"},
		"hacking-service": {"hack", "hacking", "breach", "exploit"},
		"carding":         {"card", "carding", "cvv", "dumps"},
		"malware":         {"malware", "ransomware", "trojan", "rat"},
		"phishing":        {"phish", "scam", "fake"},
		"marketplace":     {"sell", "buy", "shop", "store"},
	}

	for class, keywords := range classifications {
		for _, keyword := range keywords {
			if strings.Contains(title, keyword) {
				classes = append(classes, class)
				break
			}
		}
	}

	return classes
}

func assessThreatLevel(thread translator.TranslatedThread) string {
	title := strings.ToLower(thread.TitleTranslated)
	
	highThreat := []string{"attack", "weapon", "explosive", "ransom", "breach government"}
	mediumThreat := []string{"ddos", "hack", "exploit", "fraud"}
	
	for _, keyword := range highThreat {
		if strings.Contains(title, keyword) {
			return "high"
		}
	}
	
	for _, keyword := range mediumThreat {
		if strings.Contains(title, keyword) {
			return "medium"
		}
	}
	
	return "low"
}

func categorizePost(text string) string {
	textLower := strings.ToLower(text)
	
	if strings.Contains(textLower, "recommend") || strings.Contains(textLower, "professional") || 
	   strings.Contains(textLower, "quality") || strings.Contains(textLower, "good service") {
		return "review-positive"
	}
	
	if strings.Contains(textLower, "scam") || strings.Contains(textLower, "not safe") || 
	   strings.Contains(textLower, "warning") {
		return "warning"
	}
	
	if strings.Contains(textLower, "?") || strings.Contains(textLower, "how much") || 
	   strings.Contains(textLower, "can you") {
		return "question"
	}
	
	if strings.Contains(textLower, "approved") || strings.Contains(textLower, "verified") {
		return "endorsement"
	}
	
	return "comment"
}

func analyzeSentiment(text string) string {
	textLower := strings.ToLower(text)
	
	positive := []string{"good", "great", "excellent", "professional", "recommend", "quality", "perfect"}
	negative := []string{"bad", "scam", "unsafe", "warning", "terrible", "fraud"}
	
	posScore := 0
	negScore := 0
	
	for _, word := range positive {
		if strings.Contains(textLower, word) {
			posScore++
		}
	}
	
	for _, word := range negative {
		if strings.Contains(textLower, word) {
			negScore++
		}
	}
	
	if posScore > negScore {
		return "positive"
	} else if negScore > posScore {
		return "negative"
	}
	
	return "neutral"
}

func countAuthorPosts(thread translator.TranslatedThread, author string) int {
	count := 0
	for _, post := range thread.Posts {
		if post.Author == author {
			count++
		}
	}
	return count
}

func calculateConfidence(score int) string {
	if score >= 30 {
		return "high"
	} else if score >= 15 {
		return "medium"
	}
	return "low"
}

// SaveExtractedData saves extracted data to a JSON file
func (s *Service) SaveExtractedData(data *ExtractedData, outputPath string) error {
	jsonData, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal JSON: %w", err)
	}

	if err := os.WriteFile(outputPath, jsonData, 0644); err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}

	return nil
}

// GetLatestFile returns the most recently modified file in a directory with the given prefix
func GetLatestFile(dir, prefix string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("failed to read directory: %w", err)
	}

	var latestFile string
	var latestTime time.Time

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			continue
		}

		if info.ModTime().After(latestTime) {
			latestTime = info.ModTime()
			latestFile = filepath.Join(dir, name)
		}
	}

	if latestFile == "" {
		return "", fmt.Errorf("no files found with prefix %s in %s", prefix, dir)
	}

	return latestFile, nil
}

// truncate truncates a string to maxLen characters
func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
