package main

import (
	"context"
	"log"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/parser"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
)

func main() {
	log.Println("=== Parser Worker ===")

	// Create context with cancellation for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	redisURL := config.GetEnv("REDIS_URL", "redis://localhost:6379")
	clickhouseDSN := os.Getenv("CLICKHOUSE_DSN")
	if clickhouseDSN == "" {
		log.Fatal("CLICKHOUSE_DSN environment variable is required")
	}

	rawTable := config.GetEnv("CLICKHOUSE_RAW_TABLE", "raw")
	parsedTable := config.GetEnv("CLICKHOUSE_PARSED_TABLE", "parsed_posts")

	// 1. Connect to Redis
	queueClient, err := queue.NewClient(redisURL)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()

	// 2. Connect to ClickHouse
	store, err := rawstore.NewClickHouseStore(clickhouseDSN)
	if err != nil {
		log.Fatalf("Failed to connect to ClickHouse: %v", err)
	}
	defer store.Close()

	log.Println("Worker ready. Waiting for URLs to parse...")
	processedCount := 0

	// Main worker loop
	for {
		// Check and move items ready for retry back to main queue
		movedCount, err := queueClient.PopRetryReady(queue.RetryFilesToParse, queue.QueueFilesToParse)
		if err != nil {
			log.Printf("Error checking retry queue: %v", err)
		}
		if movedCount > 0 {
			log.Printf("Moved %d items from retry queue to main queue", movedCount)
		}

		// Pop URL from parse queue
		var jobData struct {
			URL string `json:"url"`
		}

		found, err := queueClient.PopJSON(queue.QueueFilesToParse, 5*time.Second, &jobData)
		if err != nil {
			log.Printf("Error popping from queue: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}

		if !found {
			if processedCount > 0 && processedCount%10 == 0 {
				stats, _ := queueClient.GetStats()
				log.Printf("Idle. Processed: %d | Queue stats: %v", processedCount, stats)
			}
			continue
		}

		log.Printf("Processing: %s", jobData.URL)

		// 3. Fetch Raw HTML from ClickHouse
		readCtx, cancelRead := context.WithTimeout(ctx, 10*time.Second)
		var rawRows []rawstore.RawWebPage
		err = store.Select(readCtx, &rawRows, "SELECT * FROM "+rawTable+" WHERE url = ?", jobData.URL)
		cancelRead()

		if err != nil {
			log.Printf("  Error fetching HTML from DB: %v", err)
			// Push to retry queue instead of discarding
			_, retryErr := queueClient.PushForRetry(
				queue.RetryFilesToParse,
				jobData,
				jobData.URL, // Use URL as key for tracking attempts
				err.Error(),
			)
			if retryErr != nil {
				log.Printf("  Error scheduling retry: %v", retryErr)
			}
			continue
		}

		if len(rawRows) == 0 {
			log.Printf("  - No raw HTML rows found for %s (might not be crawled yet)", jobData.URL)
			// Push to retry queue - data might be available later
			_, retryErr := queueClient.PushForRetry(
				queue.RetryFilesToParse,
				jobData,
				jobData.URL, // Use URL as key for tracking attempts
				"no raw HTML found in database",
			)
			if retryErr != nil {
				log.Printf("  Error scheduling retry: %v", retryErr)
			}
			continue
		}

		// Use the latest/raw row's body for parsing (take index 0)
		htmlBody := rawRows[0].Body

		// 4. Parse HTML
		thread, err := parser.AutoExtract(htmlBody, jobData.URL)
		if err != nil {
			log.Printf("  Error parsing content: %v", err)
			// Push to retry queue instead of discarding
			_, retryErr := queueClient.PushForRetry(
				queue.RetryFilesToParse,
				jobData,
				jobData.URL, // Use URL as key for tracking attempts
				err.Error(),
			)
			if retryErr != nil {
				log.Printf("  Error scheduling retry: %v", retryErr)
			}
			continue
		}

		// 5. Transform to ClickHouse Structs
		// Flatten the Threads -> Posts hierarchy into a list of parser.ParsedPost
		var batchRows []parser.ParsedPost

		for _, post := range thread.Posts {

			// Skip posts with empty text
			if strings.TrimSpace(post.Text) == "" {
				continue
			}

			// Handle metadata map
			attrs := make(map[string]string)
			// fill attrs if your parser extracts generic metadata
			// attrs["reputation"] = post.UserReputation
			// attrs["is_verified"] = "true"

			// Handle missing Post ID (generate one if missing)
			pID := post.ID
			if pID == "" {
				pID = uuid.New().String()
			}

			row := parser.ParsedPost{
				PostID:      pID,
				ThreadTitle: thread.Title,
				URL:         jobData.URL,
				ForumPath:   thread.Tags, // Assuming tags map to forum path
				Author:      post.Author,
				PostDate:    post.ParsedDate, // Ensure this is a valid time.Time
				ParsedAt:    time.Now(),
				TextContent: post.Text,
				Attributes:  attrs,
			}
			batchRows = append(batchRows, row)
		}

		// 6. Insert Batch into ClickHouse
		if len(batchRows) > 0 {
			writeCtx, cancelWrite := context.WithTimeout(ctx, 30*time.Second)
			err := store.InsertBatch(writeCtx, parsedTable, batchRows)
			cancelWrite()

			if err != nil {
				log.Printf("  Error inserting parsed posts: %v", err)
				continue
			}

			log.Printf("  ✓ Inserted %d posts", len(batchRows))

			// 7. Push to Translate Queue
			// We push the URL again, or specific Post IDs depending on how your translator works.
			// Pushing the URL allows the translator to fetch all posts for that URL from DB.
			err = queueClient.Push(
				queue.QueueFilesToTranslate,
				map[string]interface{}{
					"url":    jobData.URL,
					"source": "clickhouse",
				},
			)
			if err != nil {
				log.Printf("  Error pushing to translate queue: %v", err)
			}

		} else {
			log.Printf("  - No posts found in %s", jobData.URL)
		}

		processedCount++
	}
}
