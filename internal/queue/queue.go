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
	QueueURLsToCrawl    = "queue:urls_to_crawl"
	QueueFilesToExtract = "queue:files_to_extract"
	QueueRawToLLM       = "queue:raw_to_llm"

	// Retry queues (sorted sets with timestamp as score)
	RetryURLsToCrawl    = "retry:urls_to_crawl"
	RetryFilesToExtract = "retry:files_to_extract"
	RetryRawToLLM       = "retry:raw_to_llm"

	// Sets for deduplication
	SetCrawledURLs        = "set:crawled_urls"
	SetCrawledContentHash = "set:crawled_content_hash"
	SetExtractQueued      = "set:extract_queued"
	SetLLMQueued          = "set:llm_queued"
	SetLLMProcessed       = "set:llm_processed"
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

// PushUnique adds to queue only if not in the dedup set
// Returns true if item was added
func (c *Client) PushUnique(queueName, setName string, data interface{}, key string) (bool, error) {
	// Check if already processed
	exists, err := c.IsInSet(setName, key)
	if err != nil {
		return false, err
	}
	if exists {
		return false, nil // Already processed
	}

	// Add to set and queue atomically using pipeline
	pipe := c.redis.Pipeline()
	pipe.SAdd(c.ctx, setName, key)
	pipe.RPush(c.ctx, queueName, mustMarshal(data))

	_, err = pipe.Exec(c.ctx)
	if err != nil {
		return false, fmt.Errorf("failed to push unique: %w", err)
	}

	return true, nil
}

// PushWithPriority adds to a priority queue (sorted set) with a score
// Higher scores = higher priority
// Returns true if item was added (not already in dedup set)
func (c *Client) PushWithPriority(queueName, setName string, data interface{}, key string, score float64) (bool, error) {
	// Check if already processed
	exists, err := c.IsInSet(setName, key)
	if err != nil {
		return false, err
	}
	if exists {
		return false, nil // Already processed
	}

	// Add to set and priority queue (sorted set) atomically
	pipe := c.redis.Pipeline()
	pipe.SAdd(c.ctx, setName, key)
	pipe.ZAdd(c.ctx, queueName, redis.Z{
		Score:  score,
		Member: mustMarshal(data),
	})

	_, err = pipe.Exec(c.ctx)
	if err != nil {
		return false, fmt.Errorf("failed to push with priority: %w", err)
	}

	return true, nil
}

// PopHighestPriority pops the item with highest score from a priority queue (sorted set)
// Blocks until an item is available or timeout is reached
// Returns nil data if queue is empty after timeout
func (c *Client) PopHighestPriority(queueName string, timeout time.Duration) ([]byte, error) {
	deadline := time.Now().Add(timeout)

	for {
		// Try to pop the highest score item (ZPOPMAX)
		result, err := c.redis.ZPopMax(c.ctx, queueName, 1).Result()
		if err != nil && err != redis.Nil {
			return nil, fmt.Errorf("failed to pop from priority queue: %w", err)
		}

		// If we got an item, return it
		if len(result) > 0 {
			return []byte(result[0].Member.(string)), nil
		}

		// Check if timeout exceeded
		if time.Now().After(deadline) {
			return nil, nil // Timeout reached, queue empty
		}

		// Sleep briefly before retrying (100ms)
		time.Sleep(100 * time.Millisecond)
	}
}

// PopHighestPriorityJSON pops and unmarshals JSON data from priority queue
func (c *Client) PopHighestPriorityJSON(queueName string, timeout time.Duration, dest interface{}) (bool, error) {
	data, err := c.PopHighestPriority(queueName, timeout)
	if err != nil {
		return false, err
	}
	if data == nil {
		return false, nil // Queue empty
	}

	if err := json.Unmarshal(data, dest); err != nil {
		return false, fmt.Errorf("failed to unmarshal data: %w", err)
	}

	return true, nil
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

// mustMarshal marshals data or panics (for internal use)
func mustMarshal(v interface{}) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(data)
}

// RetryJob wraps job data with retry metadata
type RetryJob struct {
	Data          json.RawMessage `json:"data"`
	Attempts      int             `json:"attempts"`
	LastError     string          `json:"last_error,omitempty"`
	OriginalQueue string          `json:"original_queue"`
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
	err = c.redis.ZAdd(c.ctx, retryQueueName, redis.Z{
		Score:  retryTimestamp,
		Member: mustMarshal(retryJob),
	}).Err()

	if err != nil {
		return false, fmt.Errorf("failed to push to retry queue: %w", err)
	}

	log.Printf("Scheduled retry #%d for %s in %s after %v (at %s), error: %s",
		newAttempts, itemKey, retryQueueName, delay, retryAt.Format(time.RFC3339), lastError)

	return true, nil
}

// PopRetryReady checks retry queue and moves ready items back to main queue
// Returns the number of items moved
func (c *Client) PopRetryReady(retryQueueName, mainQueueName string) (int, error) {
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

		// Push back to main queue (Data is already JSON, convert to string)
		if err := c.redis.RPush(c.ctx, mainQueueName, string(retryJob.Data)).Err(); err != nil {
			log.Printf("Failed to push retry item to main queue: %v", err)
			continue
		}

		// Remove from retry queue
		if err := c.redis.ZRem(c.ctx, retryQueueName, z.Member).Err(); err != nil {
			log.Printf("Failed to remove from retry queue: %v", err)
			// Item was pushed to main queue, so continue anyway
		}

		count++
		log.Printf("Moved retry item (attempt #%d, last error: %s) from %s to %s",
			retryJob.Attempts, retryJob.LastError, retryQueueName, mainQueueName)
	}

	return count, nil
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

		// Push back to priority queue (sorted set) with score based on retry attempts
		// Higher attempts = lower priority (higher score value in ZPopMax means higher priority)
		// We use negative attempts so items with fewer retries get processed first
		score := float64(-retryJob.Attempts)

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
