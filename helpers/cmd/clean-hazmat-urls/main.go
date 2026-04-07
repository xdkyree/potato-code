package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/filter"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
)

type keyStats struct {
	Key     string
	Kind    string
	Scanned int
	Matched int
	Removed int
	Elapsed time.Duration
}

const (
	scanCount   = 1000
	removeBatch = 500
	listBatch   = 1000
)

func main() {
	cfg := config.Load()

	dryRun := flag.Bool("dry-run", false, "Preview removals without mutating Redis")
	redisURL := flag.String("redis-url", config.GetEnv("REDIS_URL", "redis://localhost:6379"), "Redis connection URL")
	hazmatFile := flag.String("hazmat-file", cfg.Filter.HazmatFilePath, "Path to hazmat terms file")
	includeCrawledURLs := flag.Bool("include-crawled-urls", false, "Also scan set:crawled_urls (can be very large and slow)")
	progressEvery := flag.Int("progress-every", 100000, "Emit progress every N scanned items per key (0 disables)")
	flag.Parse()

	log.Println("=== Redis Hazmat URL Cleanup ===")
	if *dryRun {
		log.Println("Mode: DRY RUN (no changes will be made)")
	} else {
		log.Println("Mode: LIVE (matching entries will be removed)")
	}

	redisClient, err := newRedisClient(*redisURL)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer redisClient.Close()

	hazmat := filter.NewHazmatFilter()
	if err := hazmat.LoadTermsFromFile(*hazmatFile, filter.NewOSFileLoader()); err != nil {
		log.Fatalf("Failed to load hazmat terms from %s: %v", *hazmatFile, err)
	}
	log.Printf("Loaded %d hazmat terms from %s", hazmat.TermCount(), *hazmatFile)

	ctx := context.Background()

	setKeys := []string{
		queue.SetExtractQueued,
		queue.SetLLMQueued,
		queue.SetLLMProcessed,
		queue.SetFilteredOut,
		queue.SetScreenshotQueued,
		queue.SetScreenshotProcessed,
	}
	if *includeCrawledURLs {
		setKeys = append([]string{queue.SetCrawledURLs}, setKeys...)
	} else {
		log.Printf("Skipping %s by default. Use --include-crawled-urls to scan it.", queue.SetCrawledURLs)
	}
	listKeys := []string{
		queue.QueueURLsToCrawl,
		queue.QueueFilesToExtract,
		queue.QueueLLMToScreenshot,
	}
	zsetKeys := []string{
		queue.QueueRawToLLM,
		queue.RetryURLsToCrawl,
		queue.RetryFilesToExtract,
		queue.RetryRawToLLM,
		queue.RetryLLMToScreenshot,
	}
	hashKeys := []string{
		queue.RetryURLsToCrawl + ":attempts",
		queue.RetryFilesToExtract + ":attempts",
		queue.RetryRawToLLM + ":attempts",
		queue.RetryLLMToScreenshot + ":attempts",
	}

	var allStats []keyStats

	for _, key := range setKeys {
		stats, err := cleanURLSet(ctx, redisClient, key, hazmat, *dryRun, *progressEvery)
		if err != nil {
			log.Fatalf("Failed cleaning set %s: %v", key, err)
		}
		allStats = append(allStats, stats)
	}

	for _, key := range listKeys {
		stats, err := cleanListQueue(ctx, redisClient, key, hazmat, *dryRun, *progressEvery)
		if err != nil {
			log.Fatalf("Failed cleaning list %s: %v", key, err)
		}
		allStats = append(allStats, stats)
	}

	for _, key := range zsetKeys {
		stats, err := cleanZSetQueue(ctx, redisClient, key, hazmat, *dryRun, *progressEvery)
		if err != nil {
			log.Fatalf("Failed cleaning sorted set %s: %v", key, err)
		}
		allStats = append(allStats, stats)
	}

	for _, key := range hashKeys {
		stats, err := cleanRetryAttemptHash(ctx, redisClient, key, hazmat, *dryRun, *progressEvery)
		if err != nil {
			log.Fatalf("Failed cleaning hash %s: %v", key, err)
		}
		allStats = append(allStats, stats)
	}

	printSummary(allStats, *dryRun)
}

func newRedisClient(redisURL string) (*redis.Client, error) {
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("invalid Redis URL: %w", err)
	}

	if opts.DialTimeout == 0 {
		opts.DialTimeout = 10 * time.Second
	}
	if opts.ReadTimeout == 0 {
		opts.ReadTimeout = 2 * time.Minute
	}
	if opts.WriteTimeout == 0 {
		opts.WriteTimeout = 30 * time.Second
	}

	client := redis.NewClient(opts)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to connect to Redis: %w", err)
	}

	log.Printf("✓ Connected to Redis at %s", redisURL)
	return client, nil
}

func cleanURLSet(ctx context.Context, redisClient *redis.Client, key string, hazmat *filter.HazmatFilter, dryRun bool, progressEvery int) (keyStats, error) {
	stats := keyStats{Key: key, Kind: "set"}
	started := time.Now()
	log.Printf("[%s] scanning %s...", stats.Kind, key)

	var cursor uint64
	toRemove := make([]string, 0, removeBatch)
	nextProgress := progressEvery

	for {
		members, nextCursor, err := redisClient.SScan(ctx, key, cursor, "*", scanCount).Result()
		if err == redis.Nil {
			break
		}
		if err != nil {
			return stats, err
		}

		stats.Scanned += len(members)
		if progressEvery > 0 && stats.Scanned >= nextProgress {
			log.Printf("[%s] %s progress scanned=%d matched=%d", stats.Kind, key, stats.Scanned, stats.Matched)
			nextProgress += progressEvery
		}
		for _, member := range members {
			if found, _ := hazmat.ContainsHazmatTermInURL(member); found {
				stats.Matched++
				toRemove = append(toRemove, member)
			}
		}

		if !dryRun && len(toRemove) >= removeBatch {
			removed, err := redisClient.SRem(ctx, key, stringsToInterfaces(toRemove)...).Result()
			if err != nil {
				return stats, err
			}
			stats.Removed += int(removed)
			toRemove = toRemove[:0]
		}

		cursor = nextCursor
		if cursor == 0 {
			break
		}
	}

	if !dryRun && len(toRemove) > 0 {
		removed, err := redisClient.SRem(ctx, key, stringsToInterfaces(toRemove)...).Result()
		if err != nil {
			return stats, err
		}
		stats.Removed += int(removed)
	}

	stats.Elapsed = time.Since(started)
	log.Printf("[%s] done %s scanned=%d matched=%d removed=%d elapsed=%s",
		stats.Kind, key, stats.Scanned, stats.Matched, stats.Removed, stats.Elapsed.Round(time.Second))

	return stats, nil
}

func cleanListQueue(ctx context.Context, redisClient *redis.Client, key string, hazmat *filter.HazmatFilter, dryRun bool, progressEvery int) (keyStats, error) {
	stats := keyStats{Key: key, Kind: "list"}
	started := time.Now()
	log.Printf("[%s] scanning %s...", stats.Kind, key)

	removePayloads := make(map[string]struct{})
	length, err := redisClient.LLen(ctx, key).Result()
	if err == redis.Nil {
		return stats, nil
	}
	if err != nil {
		return stats, err
	}
	nextProgress := progressEvery

	for start := int64(0); start < length; start += listBatch {
		end := start + listBatch - 1
		items, err := redisClient.LRange(ctx, key, start, end).Result()
		if err == redis.Nil {
			break
		}
		if err != nil {
			return stats, err
		}

		stats.Scanned += len(items)
		if progressEvery > 0 && stats.Scanned >= nextProgress {
			log.Printf("[%s] %s progress scanned=%d matched=%d", stats.Kind, key, stats.Scanned, stats.Matched)
			nextProgress += progressEvery
		}
		for _, item := range items {
			url, ok := extractURL(item)
			if !ok {
				continue
			}
			if found, _ := hazmat.ContainsHazmatTermInURL(url); found {
				stats.Matched++
				removePayloads[item] = struct{}{}
			}
		}
	}

	if !dryRun && len(removePayloads) > 0 {
		for payload := range removePayloads {
			removed, err := redisClient.LRem(ctx, key, 0, payload).Result()
			if err != nil {
				return stats, err
			}
			stats.Removed += int(removed)
		}
	}

	stats.Elapsed = time.Since(started)
	log.Printf("[%s] done %s scanned=%d matched=%d removed=%d elapsed=%s",
		stats.Kind, key, stats.Scanned, stats.Matched, stats.Removed, stats.Elapsed.Round(time.Second))

	return stats, nil
}

func cleanZSetQueue(ctx context.Context, redisClient *redis.Client, key string, hazmat *filter.HazmatFilter, dryRun bool, progressEvery int) (keyStats, error) {
	stats := keyStats{Key: key, Kind: "zset"}
	started := time.Now()
	log.Printf("[%s] scanning %s...", stats.Kind, key)

	var cursor uint64
	toRemove := make([]string, 0, removeBatch)
	nextProgress := progressEvery

	for {
		entries, nextCursor, err := redisClient.ZScan(ctx, key, cursor, "*", scanCount).Result()
		if err == redis.Nil {
			break
		}
		if err != nil {
			return stats, err
		}

		for i := 0; i+1 < len(entries); i += 2 {
			member := entries[i]
			stats.Scanned++
			if progressEvery > 0 && stats.Scanned >= nextProgress {
				log.Printf("[%s] %s progress scanned=%d matched=%d", stats.Kind, key, stats.Scanned, stats.Matched)
				nextProgress += progressEvery
			}

			url, ok := extractURL(member)
			if !ok {
				continue
			}
			if found, _ := hazmat.ContainsHazmatTermInURL(url); found {
				stats.Matched++
				toRemove = append(toRemove, member)
			}
		}

		if !dryRun && len(toRemove) >= removeBatch {
			removed, err := redisClient.ZRem(ctx, key, stringsToInterfaces(toRemove)...).Result()
			if err != nil {
				return stats, err
			}
			stats.Removed += int(removed)
			toRemove = toRemove[:0]
		}

		cursor = nextCursor
		if cursor == 0 {
			break
		}
	}

	if !dryRun && len(toRemove) > 0 {
		removed, err := redisClient.ZRem(ctx, key, stringsToInterfaces(toRemove)...).Result()
		if err != nil {
			return stats, err
		}
		stats.Removed += int(removed)
	}

	stats.Elapsed = time.Since(started)
	log.Printf("[%s] done %s scanned=%d matched=%d removed=%d elapsed=%s",
		stats.Kind, key, stats.Scanned, stats.Matched, stats.Removed, stats.Elapsed.Round(time.Second))

	return stats, nil
}

func cleanRetryAttemptHash(ctx context.Context, redisClient *redis.Client, key string, hazmat *filter.HazmatFilter, dryRun bool, progressEvery int) (keyStats, error) {
	stats := keyStats{Key: key, Kind: "hash"}
	started := time.Now()
	log.Printf("[%s] scanning %s...", stats.Kind, key)

	var cursor uint64
	toRemove := make([]string, 0, removeBatch)
	nextProgress := progressEvery

	for {
		entries, nextCursor, err := redisClient.HScan(ctx, key, cursor, "*", scanCount).Result()
		if err == redis.Nil {
			break
		}
		if err != nil {
			return stats, err
		}

		for i := 0; i+1 < len(entries); i += 2 {
			field := entries[i]
			stats.Scanned++
			if progressEvery > 0 && stats.Scanned >= nextProgress {
				log.Printf("[%s] %s progress scanned=%d matched=%d", stats.Kind, key, stats.Scanned, stats.Matched)
				nextProgress += progressEvery
			}

			if found, _ := hazmat.ContainsHazmatTermInURL(field); found {
				stats.Matched++
				toRemove = append(toRemove, field)
			}
		}

		if !dryRun && len(toRemove) >= removeBatch {
			removed, err := redisClient.HDel(ctx, key, toRemove...).Result()
			if err != nil {
				return stats, err
			}
			stats.Removed += int(removed)
			toRemove = toRemove[:0]
		}

		cursor = nextCursor
		if cursor == 0 {
			break
		}
	}

	if !dryRun && len(toRemove) > 0 {
		removed, err := redisClient.HDel(ctx, key, toRemove...).Result()
		if err != nil {
			return stats, err
		}
		stats.Removed += int(removed)
	}

	stats.Elapsed = time.Since(started)
	log.Printf("[%s] done %s scanned=%d matched=%d removed=%d elapsed=%s",
		stats.Kind, key, stats.Scanned, stats.Matched, stats.Removed, stats.Elapsed.Round(time.Second))

	return stats, nil
}

func extractURL(payload string) (string, bool) {
	trimmed := strings.TrimSpace(payload)
	if trimmed == "" {
		return "", false
	}

	var node interface{}
	if err := json.Unmarshal([]byte(trimmed), &node); err == nil {
		if urlValue, ok := findURLValue(node); ok {
			return urlValue, true
		}
	}

	if likelyURL(trimmed) {
		return trimmed, true
	}

	return "", false
}

func findURLValue(node interface{}) (string, bool) {
	switch typed := node.(type) {
	case map[string]interface{}:
		for k, v := range typed {
			if strings.EqualFold(k, "url") {
				if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s), true
				}
			}
		}

		if dataNode, ok := typed["data"]; ok {
			if urlValue, found := findURLValue(dataNode); found {
				return urlValue, true
			}
		}

		for _, v := range typed {
			if urlValue, found := findURLValue(v); found {
				return urlValue, true
			}
		}

	case []interface{}:
		for _, v := range typed {
			if urlValue, found := findURLValue(v); found {
				return urlValue, true
			}
		}

	case string:
		s := strings.TrimSpace(typed)
		if s == "" {
			return "", false
		}
		if strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") {
			var nested interface{}
			if err := json.Unmarshal([]byte(s), &nested); err == nil {
				if urlValue, found := findURLValue(nested); found {
					return urlValue, true
				}
			}
		}
		if likelyURL(s) {
			return s, true
		}
	}

	return "", false
}

func likelyURL(value string) bool {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "" {
		return false
	}
	return strings.Contains(normalized, "://") || strings.Contains(normalized, ".onion")
}

func stringsToInterfaces(values []string) []interface{} {
	out := make([]interface{}, 0, len(values))
	for _, v := range values {
		out = append(out, v)
	}
	return out
}

func printSummary(allStats []keyStats, dryRun bool) {
	sort.Slice(allStats, func(i, j int) bool {
		return allStats[i].Key < allStats[j].Key
	})

	totalScanned := 0
	totalMatched := 0
	totalRemoved := 0

	log.Println("\n--- Cleanup Summary ---")
	for _, stats := range allStats {
		totalScanned += stats.Scanned
		totalMatched += stats.Matched
		totalRemoved += stats.Removed

		if dryRun {
			log.Printf("[%s] %s scanned=%d matched=%d", stats.Kind, stats.Key, stats.Scanned, stats.Matched)
		} else {
			log.Printf("[%s] %s scanned=%d matched=%d removed=%d", stats.Kind, stats.Key, stats.Scanned, stats.Matched, stats.Removed)
		}
	}

	if dryRun {
		log.Printf("TOTAL scanned=%d matched=%d", totalScanned, totalMatched)
		log.Println("Dry run complete. Re-run without --dry-run to apply deletions.")
		return
	}

	log.Printf("TOTAL scanned=%d matched=%d removed=%d", totalScanned, totalMatched, totalRemoved)
	if totalMatched != totalRemoved {
		log.Printf("Note: matched != removed (%d vs %d). This can happen if entries were changed concurrently.", totalMatched, totalRemoved)
	}
	log.Println("Cleanup complete.")

	if totalMatched == 0 {
		fmt.Println("No hazmat URLs found in targeted Redis keys.")
	}
}
