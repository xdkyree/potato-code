package main

import (
	"context"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/screenshot"
)

func main() {
	log.Println("=== Screenshot Worker ===")

	redisURL := config.GetEnv("REDIS_URL", "redis://localhost:6379")
	clickhouseDSN := os.Getenv("CLICKHOUSE_DSN")
	if clickhouseDSN == "" {
		log.Fatal("CLICKHOUSE_DSN environment variable is required")
	}

	tableName := config.GetEnv("CLICKHOUSE_SCREENSHOT_TABLE", "screenshots")
	llmTable := config.GetEnv("CLICKHOUSE_LLM_TABLE", "llm_extracted")
	torHost := config.GetEnv("TOR_SOCKS_HOST", "tor")
	torPort := config.GetEnv("TOR_SOCKS_PORT", "9050")
	userAgent := config.GetEnv("SCREENSHOT_USER_AGENT", "Mozilla/5.0 (Windows NT 10.0; rv:91.0) Gecko/20100101 Firefox/91.0")

	captureTimeout := getEnvDurationSeconds("SCREENSHOT_CAPTURE_TIMEOUT_SECONDS", 90)
	renderWait := getEnvDurationSeconds("SCREENSHOT_RENDER_WAIT_SECONDS", 2)
	jpegQ := getEnvInt("SCREENSHOT_JPEG_QUALITY", 80)
	batchSize := getEnvInt("SCREENSHOT_BATCH_SIZE", 5)
	backfillLimit := getEnvInt("SCREENSHOT_BACKFILL_LIMIT", 100)
	backfillInterval := getEnvDurationSeconds("SCREENSHOT_BACKFILL_INTERVAL_SECONDS", 300)

	queueClient, err := queue.NewClient(redisURL)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer queueClient.Close()

	store, err := screenshot.NewStore(clickhouseDSN)
	if err != nil {
		log.Fatalf("Failed to connect to ClickHouse: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	if err := store.EnsureTable(ctx, tableName); err != nil {
		log.Fatalf("Failed to ensure screenshot table: %v", err)
	}
	log.Printf("Using ClickHouse table: %s", tableName)

	service := screenshot.NewService(
		"socks5://"+torHost+":"+torPort,
		userAgent,
		captureTimeout,
		renderWait,
		int64(jpegQ),
	)

	processedCount := 0
	batchTimeout := 30 * time.Second
	var batch []screenshot.Record
	lastBatchTime := time.Now()
	lastBackfillTime := time.Time{}

	flushBatch := func() {
		if len(batch) == 0 {
			return
		}

		insertCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		err := store.InsertBatch(insertCtx, tableName, batch)
		cancel()
		if err != nil {
			log.Printf("Error storing batch in DB: %v", err)
		} else {
			processedCount += len(batch)
			log.Printf("Saved %d screenshots to %s (processed total=%d)", len(batch), tableName, processedCount)
		}

		batch = nil
		lastBatchTime = time.Now()
	}

	enqueueBackfill := func() {
		backfillCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		jobs, err := store.EnqueueBackfillCandidates(backfillCtx, llmTable, tableName, backfillLimit)
		cancel()
		if err != nil {
			log.Printf("Backfill query failed: %v", err)
			return
		}
		if len(jobs) == 0 {
			return
		}

		enqueued := 0
		for _, j := range jobs {
			ok, err := queueClient.PushUnique(
				queue.QueueLLMToScreenshot,
				queue.SetScreenshotQueued,
				j,
				j.URL,
			)
			if err != nil {
				log.Printf("Backfill enqueue failed for %s: %v", j.URL, err)
				continue
			}
			if ok {
				enqueued++
			}
		}
		if enqueued > 0 {
			log.Printf("Backfill enqueued %d missing screenshot jobs", enqueued)
		}
	}

	enqueueBackfill()
	lastBackfillTime = time.Now()
	log.Println("Worker ready. Waiting for URLs to capture...")

	for {
		movedCount, err := queueClient.PopRetryReady(queue.RetryLLMToScreenshot, queue.QueueLLMToScreenshot)
		if err != nil {
			log.Printf("Error checking retry queue: %v", err)
		}
		if movedCount > 0 {
			log.Printf("Moved %d items from screenshot retry queue", movedCount)
		}

		if time.Since(lastBackfillTime) >= backfillInterval {
			enqueueBackfill()
			lastBackfillTime = time.Now()
		}

		if len(batch) > 0 && time.Since(lastBatchTime) > batchTimeout {
			log.Printf("Batch timeout reached, flushing %d screenshots", len(batch))
			flushBatch()
		}

		var job screenshot.Job
		found, err := queueClient.PopJSON(queue.QueueLLMToScreenshot, 2*time.Second, &job)
		if err != nil {
			log.Printf("Error popping screenshot job: %v", err)
			time.Sleep(2 * time.Second)
			continue
		}
		if !found {
			if len(batch) > 0 {
				flushBatch()
			}
			continue
		}

		if job.URL == "" {
			continue
		}
		log.Printf("Capturing screenshot: %s", job.URL)

		alreadyProcessed, err := queueClient.IsInSet(queue.SetScreenshotProcessed, job.URL)
		if err != nil {
			log.Printf("Error checking screenshot processed set for %s: %v", job.URL, err)
			continue
		}
		if alreadyProcessed {
			log.Printf("Already screenshotted, skipping: %s", job.URL)
			_ = queueClient.ClearRetryAttempts(queue.RetryLLMToScreenshot, job.URL)
			continue
		}

		hasRow, err := store.HasScreenshotForURL(ctx, tableName, job.URL)
		if err != nil {
			log.Printf("Error checking screenshot table for %s: %v", job.URL, err)
		} else if hasRow {
			log.Printf("Screenshot already in DB, marking processed: %s", job.URL)
			_, _ = queueClient.AddToSet(queue.SetScreenshotProcessed, job.URL)
			_ = queueClient.ClearRetryAttempts(queue.RetryLLMToScreenshot, job.URL)
			continue
		}

		res, err := service.CaptureFullPage(ctx, job.URL)
		if err != nil {
			log.Printf("Capture failed for %s: %v", job.URL, err)

			record := screenshot.Record{
				URL:               job.URL,
				CapturedAt:        time.Now().UTC(),
				Format:            "jpeg",
				Width:             0,
				Height:            0,
				FileSizeBytes:     0,
				ImageBlob:         "",
				CaptureError:      err.Error(),
				SourceExtractedAt: fallbackExtractedAt(job.SourceExtractedAt),
			}
			batch = append(batch, record)

			_, _ = queueClient.AddToSet(queue.SetScreenshotProcessed, job.URL)

			if !screenshot.IsPermanentError(err) {
				_, retryErr := queueClient.PushForRetry(
					queue.RetryLLMToScreenshot,
					job,
					job.URL,
					err.Error(),
				)
				if retryErr != nil {
					log.Printf("Error scheduling screenshot retry for %s: %v", job.URL, retryErr)
				}
			}

			if len(batch) >= batchSize {
				flushBatch()
			}
			continue
		}

		record := screenshot.Record{
			URL:               job.URL,
			CapturedAt:        time.Now().UTC(),
			Format:            res.Format,
			Width:             res.Width,
			Height:            res.Height,
			FileSizeBytes:     uint64(len(res.Bytes)),
			ImageBlob:         string(res.Bytes),
			CaptureError:      "",
			SourceExtractedAt: fallbackExtractedAt(job.SourceExtractedAt),
		}
		batch = append(batch, record)

		_, _ = queueClient.AddToSet(queue.SetScreenshotProcessed, job.URL)
		_ = queueClient.ClearRetryAttempts(queue.RetryLLMToScreenshot, job.URL)

		if len(batch) >= batchSize {
			flushBatch()
		}
	}
}

func getEnvInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func getEnvDurationSeconds(key string, def int) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return time.Duration(def) * time.Second
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return time.Duration(def) * time.Second
	}
	return time.Duration(n) * time.Second
}

func fallbackExtractedAt(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC()
	}
	return t.UTC()
}
