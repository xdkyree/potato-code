package main

import (
	"log"
	"os"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/translator"
)

// Translator Worker: Pulls parsed files from queue, translates content, saves translated data, pushes to extract queue

func main() {
	log.Println("=== Translator Worker ===")

	redisURL := getEnv("REDIS_URL", "redis://localhost:6379")
	libreTranslateURL := getEnv("LIBRETRANSLATE_URL", "http://libretranslate:5000")
	outputDir := getEnv("OUTPUT_DIR", "data/translated")
	targetLang := getEnv("TARGET_LANG", "en")
	batchSize := 20  // Increased for faster processing

	// Connect to Redis
	queueClient, err := queue.NewClient(redisURL)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()

	// Create LibreTranslate client
	client := translator.NewClient(libreTranslateURL)

	// Create translation service
	service := translator.NewService(client, "auto", targetLang, batchSize)

	log.Println("Worker ready. Waiting for files to translate...")

	processedCount := 0

	// Main worker loop
	for {
		// Pop filename from translate queue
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
			// Queue empty, show stats and wait
			if processedCount > 0 && processedCount%10 == 0 {
				stats, _ := queueClient.GetStats()
				log.Printf("Idle. Processed: %d | Queue stats: %v", processedCount, stats)
			}
			continue
		}

		log.Printf("Translating: %s", fileData.Filename)

		// Translate the file
		translated, err := service.TranslateFile(fileData.Filename)
		if err != nil {
			log.Printf("  Error translating: %v", err)
			continue
		}

		// Generate output filename
		timestamp := time.Now().Format("20060102150405")
		outputFile := outputDir + "/translated_" + timestamp + ".json"

		// Save translated data
		err = service.SaveTranslatedData(translated, outputFile)
		if err != nil {
			log.Printf("  Error saving: %v", err)
			continue
		}

		// Count total posts translated
		totalPosts := 0
		for _, thread := range translated.Threads {
			totalPosts += len(thread.Posts)
		}

		log.Printf("  ✓ Translated %d threads with %d posts", len(translated.Threads), totalPosts)

		// Push to extract queue
		if len(translated.Threads) > 0 {
			queueClient.PushUnique(
				queue.QueueFilesToExtract,
				queue.SetProcessedFiles,
				map[string]interface{}{
					"filename": outputFile,
					"url":      fileData.URL,
				},
				outputFile,
			)
		}

		processedCount++
	}
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
