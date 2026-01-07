package main

import (
	"log"
	"os"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/parser"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
)

// Parser Worker: Pulls filenames from queue, parses HTML, saves parsed data, pushes to translate queue

func main() {
	log.Println("=== Parser Worker ===")

	redisURL := getEnv("REDIS_URL", "redis://localhost:6379")
	outputDir := getEnv("OUTPUT_DIR", "data/parsed")

	// Connect to Redis
	queueClient, err := queue.NewClient(redisURL)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()

	log.Println("Worker ready. Waiting for files to parse...")

	processedCount := 0

	// Main worker loop
	for {
		// Pop filename from parse queue
		var fileData struct {
			Filename string `json:"filename"`
			URL      string `json:"url"`
		}

		found, err := queueClient.PopJSON(queue.QueueFilesToParse, 5*time.Second, &fileData)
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

		log.Printf("Parsing: %s", fileData.Filename)

		// Load raw document
		rawDoc, err := rawstore.LoadByPath(fileData.Filename)
		if err != nil {
			log.Printf("  Error loading file: %v", err)
			continue
		}

		// Parse HTML
		doc, err := parser.SaveParsed(outputDir, rawDoc)
		if err != nil {
			log.Printf("  Error parsing: %v", err)
			continue
		}

		totalPosts := 0
		for _, thread := range doc.Threads {
			totalPosts += len(thread.Posts)
		}

		log.Printf("  ✓ Parsed %d threads with %d posts", len(doc.Threads), totalPosts)

		// Push to translate queue if there's content
		if len(doc.Threads) > 0 {
			parsedFilename := doc.SavedPath
			queueClient.PushUnique(
				queue.QueueFilesToTranslate,
				queue.SetProcessedFiles,
				map[string]interface{}{
					"filename": parsedFilename,
					"url":      fileData.URL,
				},
				parsedFilename,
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
