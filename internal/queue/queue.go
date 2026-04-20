package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/redis/go-redis/v9"
)

// Queue names used throughout the pipeline
const (
	QueueURLsToCrawl     = "queue:urls_to_crawl"
	QueueFilesToExtract  = "queue:files_to_extract"
	QueueRawToLLM        = "queue:raw_to_llm"
	QueueLLMToScreenshot = "queue:llm_to_screenshot"

	// Retry queues (sorted sets with timestamp as score)
	RetryURLsToCrawl     = "retry:urls_to_crawl"
	RetryFilesToExtract  = "retry:files_to_extract"
	RetryRawToLLM        = "retry:raw_to_llm"
	RetryLLMToScreenshot = "retry:llm_to_screenshot"

	// Sets for deduplication
	SetCrawledURLs         = "set:crawled_urls"
	SetCrawledContentHash  = "set:crawled_content_hash"
	SetExtractQueued       = "set:extract_queued"
	SetLLMQueued           = "set:llm_queued"
	SetLLMProcessed        = "set:llm_processed"
	SetFilteredOut         = "set:filtered_out"
	SetScreenshotQueued    = "set:screenshot_queued"
	SetScreenshotProcessed = "set:screenshot_processed"
)

// Retry configuration
const (
	MaxRetries        = 5               // Maximum number of retry attempts
	InitialRetryDelay = 1 * time.Minute // Initial delay before first retry
	MaxRetryDelay     = 1 * time.Hour   // Maximum delay between retries
)

// Client wraps Redis client with queue operations
type Client struct {
	redis *redis.Client
	ctx   context.Context
}

// NewClient creates a new queue client
func NewClient(redisURL string) (*Client, error) {
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("invalid Redis URL: %w", err)
	}

	client := redis.NewClient(opts)

	// Test connection
	ctx := context.Background()
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("failed to connect to Redis: %w", err)
	}

	log.Printf("✓ Connected to Redis at %s", redisURL)

	return &Client{
		redis: client,
		ctx:   ctx,
	}, nil
}

// NewClientWithRetry creates a queue client with exponential backoff retry logic.
func NewClientWithRetry(redisURL string, maxRetries int, initialDelay time.Duration) (*Client, error) {
	if maxRetries < 1 {
		maxRetries = 1
	}

	delay := initialDelay
	if delay <= 0 {
		delay = 1 * time.Second
	}

	var lastErr error
	for i := 0; i < maxRetries; i++ {
		client, err := NewClient(redisURL)
		if err == nil {
			return client, nil
		}

		lastErr = err
		if i < maxRetries-1 {
			log.Printf("Failed to connect to Redis (attempt %d/%d): %v", i+1, maxRetries, err)
			log.Printf("Retrying in %v...", delay)
			time.Sleep(delay)
			delay *= 2
		}
	}

	return nil, fmt.Errorf("failed to connect to Redis after %d attempts: %w", maxRetries, lastErr)
}

// Close closes the Redis connection
func (c *Client) Close() error {
	return c.redis.Close()
}

// GetRedisClient returns the underlying Redis client for direct operations
func (c *Client) GetRedisClient() *redis.Client {
	return c.redis
}

// Push adds an item to a queue (right push for FIFO)
func (c *Client) Push(queueName string, data interface{}) error {
	jsonData, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("failed to marshal data: %w", err)
	}

	return c.redis.RPush(c.ctx, queueName, jsonData).Err()
}

// PopJSON pops and unmarshals JSON data from a queue (blocking with timeout).
// Returns (false, nil) if the queue is empty after the timeout.
func (c *Client) PopJSON(queueName string, timeout time.Duration, dest interface{}) (bool, error) {
	result, err := c.redis.BLPop(c.ctx, timeout, queueName).Result()
	if err == redis.Nil {
		return false, nil // Queue empty
	}
	if err != nil {
		return false, fmt.Errorf("failed to pop from queue: %w", err)
	}
	if len(result) < 2 {
		return false, fmt.Errorf("unexpected BLPop result format")
	}

	if err := json.Unmarshal([]byte(result[1]), dest); err != nil {
		return false, fmt.Errorf("failed to unmarshal data: %w", err)
	}
	return true, nil
}

// AddToSet adds an item to a set (for deduplication)
// Returns true if item was new (not already in set)
func (c *Client) AddToSet(setName, value string) (bool, error) {
	added, err := c.redis.SAdd(c.ctx, setName, value).Result()
	if err != nil {
		return false, fmt.Errorf("failed to add to set: %w", err)
	}
	return added > 0, nil
}

// IsInSet checks if an item exists in a set
func (c *Client) IsInSet(setName, value string) (bool, error) {
	return c.redis.SIsMember(c.ctx, setName, value).Result()
}

// SetSize returns the number of items in a set
func (c *Client) SetSize(setName string) (int64, error) {
	return c.redis.SCard(c.ctx, setName).Result()
}

// pushUniqueScript atomically checks the dedup set and pushes to a FIFO list.
// KEYS[1] = dedup set, KEYS[2] = queue list
// ARGV[1] = dedup key, ARGV[2] = serialised job payload
// Returns 1 if added, 0 if already present.
var pushUniqueScript = redis.NewScript(`
if redis.call('SADD', KEYS[1], ARGV[1]) == 0 then
  return 0
end
redis.call('RPUSH', KEYS[2], ARGV[2])
return 1
`)

// pushWithPriorityScript atomically checks the dedup set and adds to a sorted set.
// KEYS[1] = dedup set, KEYS[2] = sorted set
// ARGV[1] = dedup key, ARGV[2] = score (string), ARGV[3] = serialised job payload
// Returns 1 if added, 0 if already present.
var pushWithPriorityScript = redis.NewScript(`
if redis.call('SADD', KEYS[1], ARGV[1]) == 0 then
  return 0
end
redis.call('ZADD', KEYS[2], ARGV[2], ARGV[3])
return 1
`)

// PushUnique adds to queue only if not in the dedup set.
// The check and insert are performed atomically via a Lua script to eliminate
// the TOCTOU race that a pipeline-based approach has under concurrent workers.
// Returns true if item was added.
func (c *Client) PushUnique(queueName, setName string, data interface{}, key string) (bool, error) {
	payload, err := marshalToString(data)
	if err != nil {
		return false, fmt.Errorf("failed to marshal data: %w", err)
	}
	result, err := pushUniqueScript.Run(c.ctx, c.redis,
		[]string{setName, queueName},
		key, payload,
	).Int()
	if err != nil {
		return false, fmt.Errorf("failed to push unique: %w", err)
	}
	return result == 1, nil
}

// PushWithPriority adds to a priority queue (sorted set) with a score.
// Higher scores = higher priority.
// The check and insert are performed atomically via a Lua script to eliminate
// the TOCTOU race that a pipeline-based approach has under concurrent workers.
// Returns true if item was added (not already in dedup set).
func (c *Client) PushWithPriority(queueName, setName string, data interface{}, key string, score float64) (bool, error) {
	payload, err := marshalToString(data)
	if err != nil {
		return false, fmt.Errorf("failed to marshal data: %w", err)
	}
	result, err := pushWithPriorityScript.Run(c.ctx, c.redis,
		[]string{setName, queueName},
		key, fmt.Sprintf("%g", score), payload,
	).Int()
	if err != nil {
		return false, fmt.Errorf("failed to push with priority: %w", err)
	}
	return result == 1, nil
}

// PopHighestPriority pops the item with highest score from a priority queue (sorted set).
// Blocks the goroutine natively using BZPOPMAX (Redis 6.2+) until an item is available
// or the timeout elapses. Pass timeout=0 to block indefinitely.
// Returns (nil, 0, nil) if the queue is empty after the timeout.
func (c *Client) PopHighestPriority(queueName string, timeout time.Duration) ([]byte, float64, error) {
	result, err := c.redis.BZPopMax(c.ctx, timeout, queueName).Result()
	if err == redis.Nil {
		return nil, 0, nil // timeout elapsed, queue empty
	}
	if err != nil {
		return nil, 0, fmt.Errorf("failed to pop from priority queue: %w", err)
	}
	return []byte(result.Z.Member.(string)), result.Z.Score, nil
}

// PopHighestPriorityJSON pops and unmarshals JSON data from priority queue.
// Also returns the original ZSet score so callers can preserve it for retries.
func (c *Client) PopHighestPriorityJSON(queueName string, timeout time.Duration, dest interface{}) (bool, float64, error) {
	data, score, err := c.PopHighestPriority(queueName, timeout)
	if err != nil {
		return false, 0, err
	}
	if data == nil {
		return false, 0, nil // Queue empty
	}

	if err := json.Unmarshal(data, dest); err != nil {
		return false, 0, fmt.Errorf("failed to unmarshal data: %w", err)
	}

	return true, score, nil
}

// PriorityQueueLength returns the number of items in a priority queue (sorted set)
func (c *Client) PriorityQueueLength(queueName string) (int64, error) {
	return c.redis.ZCard(c.ctx, queueName).Result()
}

// GetStats returns statistics about all queues
func (c *Client) GetStats() (map[string]int64, error) {
	stats := make(map[string]int64)

	queues := []string{
		QueueURLsToCrawl,
		QueueFilesToExtract,
		QueueLLMToScreenshot,
	}

	for _, q := range queues {
		length, err := c.redis.LLen(c.ctx, q).Result()
		if err != nil {
			return nil, err
		}
		stats[q] = length
	}

	// Add priority queue (LLM queue)
	llmLength, err := c.PriorityQueueLength(QueueRawToLLM)
	if err != nil {
		return nil, err
	}
	stats[QueueRawToLLM] = llmLength

	// Add set sizes
	sets := []string{
		SetCrawledURLs,
		SetScreenshotProcessed,
	}

	for _, s := range sets {
		size, err := c.SetSize(s)
		if err != nil {
			return nil, err
		}
		stats[s] = size
	}

	return stats, nil
}

// marshalToString marshals data to a JSON string, returning an error instead of panicking.
func marshalToString(v interface{}) (string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("failed to marshal to JSON: %w", err)
	}
	return string(data), nil
}

// RetryJob wraps job data with retry metadata
type RetryJob struct {
	Data          json.RawMessage `json:"data"`
	Attempts      int             `json:"attempts"`
	LastError     string          `json:"last_error,omitempty"`
	OriginalQueue string          `json:"original_queue"`
	OriginalScore float64         `json:"original_score,omitempty"` // Preserved ZSet score for priority queue reinsertion
}

// GetRetryAttempts gets the current retry attempt count for an item
func (c *Client) GetRetryAttempts(retryQueueName, itemKey string) (int, error) {
	hashKey := retryQueueName + ":attempts"
	val, err := c.redis.HGet(c.ctx, hashKey, itemKey).Result()
	if err == redis.Nil {
		return 0, nil // No attempts yet
	}
	if err != nil {
		return 0, err
	}

	attempts := 0
	fmt.Sscanf(val, "%d", &attempts)
	return attempts, nil
}

// SetRetryAttempts sets the retry attempt count for an item
func (c *Client) SetRetryAttempts(retryQueueName, itemKey string, attempts int) error {
	hashKey := retryQueueName + ":attempts"
	return c.redis.HSet(c.ctx, hashKey, itemKey, attempts).Err()
}

// ClearRetryAttempts clears the retry attempt count for an item (on success)
func (c *Client) ClearRetryAttempts(retryQueueName, itemKey string) error {
	hashKey := retryQueueName + ":attempts"
	return c.redis.HDel(c.ctx, hashKey, itemKey).Err()
}

// PushForRetry pushes a failed item to a retry queue with exponential backoff
// Returns true if item was added, false if max retries exceeded
// itemKey is used to track retry attempts (e.g., URL)
func (c *Client) PushForRetry(retryQueueName string, data interface{}, itemKey string, lastError string) (bool, error) {
	// Get current attempt count
	attempts, err := c.GetRetryAttempts(retryQueueName, itemKey)
	if err != nil {
		return false, fmt.Errorf("failed to get retry attempts: %w", err)
	}

	if attempts >= MaxRetries {
		log.Printf("Max retries (%d) exceeded for %s in %s, discarding", MaxRetries, itemKey, retryQueueName)
		c.ClearRetryAttempts(retryQueueName, itemKey)
		return false, nil
	}

	// Increment attempt count
	newAttempts := attempts + 1
	if err := c.SetRetryAttempts(retryQueueName, itemKey, newAttempts); err != nil {
		return false, fmt.Errorf("failed to set retry attempts: %w", err)
	}

	// Calculate exponential backoff delay: 1min, 2min, 4min, 8min, 16min, up to max
	delay := InitialRetryDelay * time.Duration(1<<uint(attempts))
	if delay > MaxRetryDelay {
		delay = MaxRetryDelay
	}

	retryAt := time.Now().Add(delay)
	retryTimestamp := float64(retryAt.Unix())

	// Marshal the data
	dataJSON, err := json.Marshal(data)
	if err != nil {
		return false, fmt.Errorf("failed to marshal data: %w", err)
	}

	// Create retry job
	retryJob := RetryJob{
		Data:      dataJSON,
		Attempts:  newAttempts,
		LastError: lastError,
	}

	// Push to retry queue (sorted set) with retry timestamp as score
	memberStr, err := marshalToString(retryJob)
	if err != nil {
		return false, fmt.Errorf("failed to marshal retry job: %w", err)
	}
	err = c.redis.ZAdd(c.ctx, retryQueueName, redis.Z{
		Score:  retryTimestamp,
		Member: memberStr,
	}).Err()

	if err != nil {
		return false, fmt.Errorf("failed to push to retry queue: %w", err)
	}

	log.Printf("Scheduled retry #%d for %s in %s after %v (at %s), error: %s",
		newAttempts, itemKey, retryQueueName, delay, retryAt.Format(time.RFC3339), lastError)

	return true, nil
}

// PushForRetryPriority is like PushForRetry but stores the item's original priority-queue
// score so that PopRetryReadyToPriorityQueue can reinstate it at the correct priority.
func (c *Client) PushForRetryPriority(retryQueueName string, data interface{}, itemKey string, lastError string, originalScore float64) (bool, error) {
	attempts, err := c.GetRetryAttempts(retryQueueName, itemKey)
	if err != nil {
		return false, fmt.Errorf("failed to get retry attempts: %w", err)
	}

	if attempts >= MaxRetries {
		log.Printf("Max retries (%d) exceeded for %s in %s, discarding", MaxRetries, itemKey, retryQueueName)
		c.ClearRetryAttempts(retryQueueName, itemKey)
		return false, nil
	}

	newAttempts := attempts + 1
	if err := c.SetRetryAttempts(retryQueueName, itemKey, newAttempts); err != nil {
		return false, fmt.Errorf("failed to set retry attempts: %w", err)
	}

	delay := InitialRetryDelay * time.Duration(1<<uint(attempts))
	if delay > MaxRetryDelay {
		delay = MaxRetryDelay
	}

	retryAt := time.Now().Add(delay)
	dataJSON, err := json.Marshal(data)
	if err != nil {
		return false, fmt.Errorf("failed to marshal data: %w", err)
	}

	retryJob := RetryJob{
		Data:          dataJSON,
		Attempts:      newAttempts,
		LastError:     lastError,
		OriginalScore: originalScore,
	}

	memberStr, err := marshalToString(retryJob)
	if err != nil {
		return false, fmt.Errorf("failed to marshal retry job: %w", err)
	}
	err = c.redis.ZAdd(c.ctx, retryQueueName, redis.Z{
		Score:  float64(retryAt.Unix()),
		Member: memberStr,
	}).Err()
	if err != nil {
		return false, fmt.Errorf("failed to push to retry queue: %w", err)
	}

	log.Printf("Scheduled priority retry #%d for %s in %s after %v (original score=%.0f), error: %s",
		newAttempts, itemKey, retryQueueName, delay, originalScore, lastError)
	return true, nil
}

// popRetryReadyScript atomically moves items from the retry sorted-set to the main FIFO queue.
// KEYS[1] = retry sorted set, KEYS[2] = main list queue
// ARGV[1] = current unix timestamp (upper bound score, inclusive)
// Each ZSET member is a serialised RetryJob; the script extracts the inner 'data' field via
// cjson so that the main-queue consumers receive exactly the original job payload.
// Returns the number of items moved.
var popRetryReadyScript = redis.NewScript(`
local items = redis.call('ZRANGEBYSCORE', KEYS[1], '-inf', ARGV[1], 'LIMIT', 0, 100)
for _, item in ipairs(items) do
    local job = cjson.decode(item)
    redis.call('RPUSH', KEYS[2], cjson.encode(job['data']))
    redis.call('ZREM', KEYS[1], item)
end
return #items
`)

// PopRetryReady checks the retry queue and moves ready items back to the main queue atomically.
// Returns the number of items moved.
func (c *Client) PopRetryReady(retryQueueName, mainQueueName string) (int, error) {
	now := fmt.Sprintf("%d", time.Now().Unix())
	n, err := popRetryReadyScript.Run(c.ctx, c.redis,
		[]string{retryQueueName, mainQueueName},
		now,
	).Int()
	if err != nil {
		return 0, fmt.Errorf("failed to pop retry items: %w", err)
	}
	if n > 0 {
		log.Printf("Moved %d retry item(s) from %s to %s", n, retryQueueName, mainQueueName)
	}
	return n, nil
}

// PopRetryReadyToPriorityQueue checks retry queue and moves ready items back to priority queue (sorted set)
// Returns the number of items moved
// This is specifically for priority queues that use ZAdd/ZPopMax instead of RPush/BLPop
func (c *Client) PopRetryReadyToPriorityQueue(retryQueueName, mainQueueName string) (int, error) {
	now := float64(time.Now().Unix())

	// Get items ready for retry (score <= current time)
	result, err := c.redis.ZRangeByScoreWithScores(c.ctx, retryQueueName, &redis.ZRangeBy{
		Min:   "-inf",
		Max:   fmt.Sprintf("%f", now),
		Count: 100, // Process up to 100 items at a time
	}).Result()

	if err != nil {
		return 0, fmt.Errorf("failed to get retry items: %w", err)
	}

	if len(result) == 0 {
		return 0, nil
	}

	count := 0
	for _, z := range result {
		var retryJob RetryJob
		if err := json.Unmarshal([]byte(z.Member.(string)), &retryJob); err != nil {
			log.Printf("Failed to unmarshal retry job: %v", err)
			continue
		}

		// Push back to priority queue using the original threat score so high-priority
		// items remain high-priority after retry, consistent with the main queue convention.
		// Fall back to the minimum threshold score (50) if no score was stored.
		score := retryJob.OriginalScore
		if score == 0 {
			score = 50 // minimum extractor threshold
		}

		if err := c.redis.ZAdd(c.ctx, mainQueueName, redis.Z{
			Score:  score,
			Member: string(retryJob.Data),
		}).Err(); err != nil {
			log.Printf("Failed to push retry item to priority queue: %v", err)
			continue
		}

		// Remove from retry queue
		if err := c.redis.ZRem(c.ctx, retryQueueName, z.Member).Err(); err != nil {
			log.Printf("Failed to remove from retry queue: %v", err)
			// Item was pushed to main queue, so continue anyway
		}

		count++
		log.Printf("Moved retry item (attempt #%d, last error: %s) from %s to priority queue %s",
			retryJob.Attempts, retryJob.LastError, retryQueueName, mainQueueName)
	}

	return count, nil
}
