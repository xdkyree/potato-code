package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/parser"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
	"github.com/kyree/darkweb-intel-pipeline/internal/translator"
)

// Translator Worker: Pulls parsed files from queue, translates content, saves translated data, pushes to extract queue

func main() {
	log.Println("=== Translator Worker ===")

	// Create context with cancellation for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	redisURL := config.GetEnv("REDIS_URL", "redis://localhost:6379")
	libreTranslateURL := config.GetEnv("LIBRETRANSLATE_URL", "http://libretranslate:5000")
	targetLang := config.GetEnv("TARGET_LANG", "en")
	batchSize := 20 // Increased for faster processing
	clickhouseDSN := os.Getenv("CLICKHOUSE_DSN")
	if clickhouseDSN == "" {
		log.Fatal("CLICKHOUSE_DSN environment variable is required")
	}
	translationsTable := config.GetEnv("CLICKHOUSE_TRANSLATIONS_TABLE", "post_translations_libre")
	parsedTable := config.GetEnv("CLICKHOUSE_PARSED_TABLE", "parsed_posts")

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

	// Connect to ClickHouse
	store, err := rawstore.NewClickHouseStore(clickhouseDSN)
	if err != nil {
		log.Fatalf("Failed to connect to ClickHouse: %v", err)
	}
	defer store.Close()

	log.Println("Worker ready. Waiting for files to translate...")

	processedCount := 0

	// Main worker loop
	for {
		// Check and move items ready for retry back to main queue
		movedCount, err := queueClient.PopRetryReady(queue.RetryFilesToTranslate, queue.QueueFilesToTranslate)
		if err != nil {
			log.Printf("Error checking retry queue: %v", err)
		}
		if movedCount > 0 {
			log.Printf("Moved %d items from retry queue to main queue", movedCount)
		}

		// Pop URL from translate queue
		var fileData translator.TranslateJob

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

		log.Printf("Translating job: url=%s", fileData.URL)

		// Fetch parsed posts from ClickHouse and group into threads
		var parsedRows []parser.ParsedPost
		readCtx, cancelRead := context.WithTimeout(ctx, 10*time.Second)
		err = store.Select(readCtx, &parsedRows, "SELECT * FROM "+parsedTable+" WHERE url = ? ORDER BY post_date", fileData.URL)
		cancelRead()
		if err != nil {
			log.Printf("  Error fetching parsed posts from DB: %v", err)
			// Push to retry queue instead of discarding
			_, retryErr := queueClient.PushForRetry(
				queue.RetryFilesToTranslate,
				fileData,
				fileData.URL, // Use URL as key for tracking attempts
				err.Error(),
			)
			if retryErr != nil {
				log.Printf("  Error scheduling retry: %v", retryErr)
			}
			continue
		}

		if len(parsedRows) == 0 {
			log.Printf("  No parsed posts found for URL: %s (might not be parsed yet)", fileData.URL)
			// Push to retry queue - data might be available later
			_, retryErr := queueClient.PushForRetry(
				queue.RetryFilesToTranslate,
				fileData,
				fileData.URL, // Use URL as key for tracking attempts
				"no parsed posts found in database",
			)
			if retryErr != nil {
				log.Printf("  Error scheduling retry: %v", retryErr)
			}
			continue
		}

		// Group posts by thread title and preserve forum path (take first seen)
		threadsMap := map[string][]translator.Post{}
		threadsPath := map[string][]string{}
		for _, pr := range parsedRows {
			// Map parser.ParsedPost -> translator.Post
			p := translator.Post{
				ID:         pr.PostID,
				Order:      0,
				Author:     pr.Author,
				ParsedDate: pr.PostDate,
				Text:       pr.TextContent,
			}
			threadsMap[pr.ThreadTitle] = append(threadsMap[pr.ThreadTitle], p)
			if len(threadsPath[pr.ThreadTitle]) == 0 && len(pr.ForumPath) > 0 {
				// preserve the first non-empty forum path seen for this thread
				threadsPath[pr.ThreadTitle] = pr.ForumPath
			}
		}

		// Build ParsedData
		var parsedData translator.ParsedData
		parsedData.ParsedAt = time.Now()
		for title, posts := range threadsMap {
			t := translator.Thread{
				Title:     title,
				ForumPath: threadsPath[title],
				Posts:     posts,
			}
			parsedData.Threads = append(parsedData.Threads, t)
		}

		// Translate each thread
		translated := &translator.TranslatedData{
			TranslatedAt: time.Now(),
			SourceFile:   "from_clickhouse",
			SourceLang:   "auto",
			TargetLang:   targetLang,
		}
		for _, th := range parsedData.Threads {
			tr, err := service.TranslateThread(th)
			if err != nil {
				log.Printf("  Error translating thread %s: %v", th.Title, err)
				continue
			}
			translated.Threads = append(translated.Threads, tr)
		}

		// Prepare rows for ClickHouse
		var rows []translator.PostTranslationRow
		for _, thread := range translated.Threads {
			for _, post := range thread.Posts {
				row := translator.PostTranslationRow{
					PostID:                post.ID,
					DetectedLanguage:      translated.SourceLang,
					TranslatedThreadTitle: thread.TitleTranslated,
					URL:                   fileData.URL,
					ForumPath:             thread.ForumPath,
					Author:                post.Author,
					PostDate:              post.ParsedDate,
					TranslatedAt:          translated.TranslatedAt,
					TranslatedTextContent: post.TextTranslated,
					Attributes:            map[string]string{},
				}
				rows = append(rows, row)
			}
		}

		// Insert into ClickHouse
		if len(rows) > 0 {
			insertCtx, cancelInsert := context.WithTimeout(ctx, 30*time.Second)
			err := translator.InsertTranslations(insertCtx, store, translationsTable, rows)
			cancelInsert()

			if err != nil {
				log.Printf("  Error inserting translations to DB: %v", err)
				continue
			}

			log.Printf("  ✓ Inserted %d translated posts into %s", len(rows), translationsTable)

			// Push to extract queue
			queueClient.PushUnique(
				queue.QueueFilesToExtract,
				queue.SetProcessedFiles,
				map[string]interface{}{
					"url": fileData.URL,
				},
				fileData.URL,
			)
		}

		processedCount++
	}
}
