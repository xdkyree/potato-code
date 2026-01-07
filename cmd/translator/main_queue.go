package main

import (
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/translator"
)

// Translator Worker: Pulls files from queue, translates, pushes to extract queue

func main() {
	log.Println("=== Translator Worker ===")

	redisURL := getEnv("REDIS_URL", "redis://localhost:6379")
	apiURL := getEnv("TRANSLATOR_API_URL", "http://libretranslate:5000")
	inputDir := getEnv("INPUT_DIR", "data/parsed")
	outputDir := getEnv("OUTPUT_DIR", "data/translated")

	// Connect to Redis
	queueClient, err := queue.NewClient(redisURL)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()

	// Create translator client
	transClient := translator.NewClient(apiURL, "en")

	log.Printf("Worker ready. API: %s", apiURL)

	processedCount := 0

	for {
		// Pop file from translate queue
		var fileData struct {
			Filename string `json:"filename"`
			URL      string `json:"url"`
		}

		found, err := queueClient.PopJSON(queue.QueueFilesToTranslate, 5*time.Second, &fileData)
		if err != nil {
			log.Printf("Error popping from queue: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}

		if !found {
			continue
		}

		log.Printf("Translating: %s", fileData.Filename)

		// Translate
		service := translator.NewService(transClient, inputDir, outputDir)
		result, err := service.TranslateFile(filepath.Join(inputDir, filepath.Base(fileData.Filename)))
		if err != nil {
			log.Printf("  Error translating: %v", err)
			continue
		}

		log.Printf("  ✓ Translated %d threads → %s", result.ThreadsProcessed, result.OutputFile)

		// Push to extract queue
		queueClient.Push(queue.QueueFilesToExtract, map[string]string{
			"filename": result.OutputFile,
			"url":      fileData.URL,
		})

		processedCount++
	}
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
