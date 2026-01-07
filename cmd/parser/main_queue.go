package main

import (
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/parser"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
)

// Parser Worker: Pulls files from queue, parses HTML, pushes to translate queue

func main() {
	log.Println("=== Parser Worker ===")

	redisURL := getEnv("REDIS_URL", "redis://localhost:6379")
	inputDir := getEnv("INPUT_DIR", "data/raw")
	outputDir := getEnv("OUTPUT_DIR", "data/parsed")

	// Connect to Redis
	queueClient, err := queue.NewClient(redisURL)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()

	log.Printf("Worker ready. Waiting for files to parse...")

	processedCount := 0

	for {
		// Pop file from parse queue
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
			continue
		}

		log.Printf("Parsing: %s", fileData.Filename)

		// Load raw file
		rawDoc, err := rawstore.LoadByPath(filepath.Join(inputDir, filepath.Base(fileData.Filename)))
		if err != nil {
			log.Printf("  Error loading file: %v", err)
			continue
		}

		// Parse
		doc, err := parser.SaveParsed(outputDir, rawDoc)
		if err != nil {
			log.Printf("  Error parsing: %v", err)
			continue
		}

		totalPosts := 0
		for _, thread := range doc.Threads {
			totalPosts += len(thread.Posts)
		}

		log.Printf("  ✓ Parsed %d threads, %d posts → %s", len(doc.Threads), totalPosts, doc.Filename)

		// Push to translate queue
		queueClient.Push(queue.QueueFilesToTranslate, map[string]string{
			"filename": doc.Filename,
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
