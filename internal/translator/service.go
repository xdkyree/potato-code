package translator

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Service handles the translation of parsed data files
type Service struct {
	client     *Client
	sourceLang string
	targetLang string
	batchSize  int
}

// NewService creates a new translation service
func NewService(client *Client, sourceLang, targetLang string, batchSize int) *Service {
	return &Service{
		client:     client,
		sourceLang: sourceLang,
		targetLang: targetLang,
		batchSize:  batchSize,
	}
}

// TranslateFile reads a parsed JSON file, translates its content, and returns translated data
func (s *Service) TranslateFile(inputPath string) (*TranslatedData, error) {
	// Read input file
	data, err := os.ReadFile(inputPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read input file: %w", err)
	}

	// Parse JSON
	var parsed ParsedData
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse JSON: %w", err)
	}

	log.Printf("Translating file: %s (%d threads)", filepath.Base(inputPath), len(parsed.Threads))

	// Create translated data structure
	translated := &TranslatedData{
		TranslatedAt: time.Now(),
		SourceFile:   filepath.Base(inputPath),
		SourceLang:   s.sourceLang,
		TargetLang:   s.targetLang,
		Threads:      make([]TranslatedThread, 0, len(parsed.Threads)),
	}

	// Translate each thread
	for i, thread := range parsed.Threads {
		log.Printf("  [%d/%d] Translating thread: %s", i+1, len(parsed.Threads), truncate(thread.Title, 50))
		
		translatedThread, err := s.translateThread(thread)
		if err != nil {
			return nil, fmt.Errorf("failed to translate thread %d: %w", i, err)
		}
		
		translated.Threads = append(translated.Threads, translatedThread)
	}

	log.Printf("✓ Translated %d threads", len(translated.Threads))
	return translated, nil
}

// translateThread translates a single thread and all its posts
func (s *Service) translateThread(thread Thread) (TranslatedThread, error) {
	result := TranslatedThread{
		Title:     thread.Title,
		ForumPath: thread.ForumPath,
		Posts:     make([]TranslatedPost, 0, len(thread.Posts)),
	}

	// Translate thread title
	if thread.Title != "" {
		translated, err := s.client.Translate(thread.Title, s.sourceLang, s.targetLang)
		if err != nil {
			return result, fmt.Errorf("failed to translate title: %w", err)
		}
		result.TitleTranslated = translated
	}

	// Translate posts in batches
	if len(thread.Posts) > 0 {
		translatedPosts, err := s.translatePosts(thread.Posts)
		if err != nil {
			return result, fmt.Errorf("failed to translate posts: %w", err)
		}
		result.Posts = translatedPosts
	}

	return result, nil
}

// translatePosts translates multiple posts efficiently using batching
func (s *Service) translatePosts(posts []Post) ([]TranslatedPost, error) {
	results := make([]TranslatedPost, len(posts))

	// Collect all texts to translate
	texts := make([]string, 0, len(posts))
	indices := make([]int, 0, len(posts))
	
	for i, post := range posts {
		if post.Text != "" {
			texts = append(texts, post.Text)
			indices = append(indices, i)
		}
	}

	// Translate in batches
	allTranslations := make([]string, 0, len(texts))
	
	for i := 0; i < len(texts); i += s.batchSize {
		end := i + s.batchSize
		if end > len(texts) {
			end = len(texts)
		}
		
		batch := texts[i:end]
		log.Printf("    Translating batch of %d posts...", len(batch))
		
		translations, err := s.client.TranslateBatch(batch, s.sourceLang, s.targetLang)
		if err != nil {
			return nil, fmt.Errorf("failed to translate batch: %w", err)
		}
		
		allTranslations = append(allTranslations, translations...)
	}

	// Map translations back to posts
	for i, post := range posts {
		results[i] = TranslatedPost{
			ID:         post.ID,
			Order:      post.Order,
			Author:     post.Author,
			ParsedDate: post.ParsedDate,
			Text:       post.Text,
		}
	}

	// Fill in translations
	for i, idx := range indices {
		if i < len(allTranslations) {
			results[idx].TextTranslated = allTranslations[i]
		}
	}

	return results, nil
}

// TranslatePosts is a public wrapper around the internal batching translator.
func (s *Service) TranslatePosts(posts []Post) ([]TranslatedPost, error) {
	return s.translatePosts(posts)
}

// TranslateThread is a public wrapper that translates a Thread into a TranslatedThread.
func (s *Service) TranslateThread(thread Thread) (TranslatedThread, error) {
	return s.translateThread(thread)
}

// SaveTranslatedData saves translated data to a JSON file
func (s *Service) SaveTranslatedData(data *TranslatedData, outputPath string) error {
	jsonData, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal JSON: %w", err)
	}

	if err := os.WriteFile(outputPath, jsonData, 0644); err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}

	return nil
}

// truncate truncates a string to maxLen characters
func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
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
