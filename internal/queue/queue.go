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
	QueueURLsToScrape    = "queue:urls_to_scrape"
	QueueFilesToParse    = "queue:files_to_parse"
	QueueFilesToTranslate = "queue:files_to_translate"
	QueueFilesToExtract  = "queue:files_to_extract"
	QueueFilesToAnalyze  = "queue:files_to_analyze"
	QueueRawToLLM        = "queue:raw_to_llm"

	// Sets for deduplication
	SetProcessedURLs     = "set:processed_urls"
	SetCrawledURLs       = "set:crawled_urls"
	SetQueuedCrawlURLs   = "set:queued_crawl_urls"  // Track URLs in crawl queue
	SetProcessedFiles    = "set:processed_files"
	SetLLMQueued         = "set:llm_queued"          // Track URLs queued for LLM
	SetLLMProcessed      = "set:llm_processed"       // Track URLs processed by LLM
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

// Pop removes and returns an item from a queue (blocking with timeout)
// Returns nil if queue is empty after timeout
func (c *Client) Pop(queueName string, timeout time.Duration) ([]byte, error) {
	result, err := c.redis.BLPop(c.ctx, timeout, queueName).Result()
	if err == redis.Nil {
		return nil, nil // Queue empty
	}
	if err != nil {
		return nil, fmt.Errorf("failed to pop from queue: %w", err)
	}

	// BLPop returns [queueName, value]
	if len(result) < 2 {
		return nil, fmt.Errorf("unexpected result format")
	}

	return []byte(result[1]), nil
}

// PopJSON pops and unmarshals JSON data
func (c *Client) PopJSON(queueName string, timeout time.Duration, dest interface{}) (bool, error) {
	data, err := c.Pop(queueName, timeout)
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

// QueueLength returns the number of items in a queue
func (c *Client) QueueLength(queueName string) (int64, error) {
	return c.redis.LLen(c.ctx, queueName).Result()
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

// RemoveFromSet removes an item from a set
func (c *Client) RemoveFromSet(setName, value string) error {
	return c.redis.SRem(c.ctx, setName, value).Err()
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

// GetStats returns statistics about all queues
func (c *Client) GetStats() (map[string]int64, error) {
	stats := make(map[string]int64)

	queues := []string{
		QueueURLsToCrawl,
		QueueURLsToScrape,
		QueueFilesToParse,
		QueueFilesToTranslate,
		QueueFilesToExtract,
		QueueFilesToAnalyze,
	}

	for _, q := range queues {
		length, err := c.QueueLength(q)
		if err != nil {
			return nil, err
		}
		stats[q] = length
	}

	// Add set sizes
	sets := []string{
		SetProcessedURLs,
		SetCrawledURLs,
		SetProcessedFiles,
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
