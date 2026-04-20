package seeder

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/crawler"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/kyree/darkweb-intel-pipeline/internal/torhttp"
	"github.com/redis/go-redis/v9"
)

const (
	RedisKeyKeywords    = "seeder:keywords"
	RedisKeyLastCrawled = "seeder:last_crawled"
	RedisKeyReady       = "seeder:ready"
	RecrawlInterval     = 24 * time.Hour
)

type Monitor struct {
	redis    *redis.Client
	queue    *queue.Client
	searcher *Searcher
	ctx      context.Context
	interval time.Duration
}

func NewMonitor(redisURL string, torConfig torhttp.ClientConfig, checkInterval time.Duration, enginesFile string) (*Monitor, error) {
	// Queue client for pushing jobs - also provides the Redis client used for
	// seeder state operations, avoiding a second connection to the same server.
	qClient, err := queue.NewClient(redisURL)
	if err != nil {
		return nil, err
	}

	// Tor client
	torClient, err := torhttp.NewTorHTTPClient(torConfig)
	if err != nil {
		return nil, err
	}

	// Load search engines from file
	engines, err := LoadEngines(enginesFile)
	if err != nil {
		return nil, fmt.Errorf("failed to load engines from %s: %w", enginesFile, err)
	}
	log.Printf("Loaded %d search engines from %s", len(engines), enginesFile)

	return &Monitor{
		redis:    qClient.GetRedisClient(),
		queue:    qClient,
		searcher: NewSearcher(torClient, engines),
		ctx:      context.Background(),
		interval: checkInterval,
	}, nil
}

	func (m *Monitor) Start(ctx context.Context) {
	log.Println("Starting Seeder Monitor...")
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()

	// Initial run
	m.runCycle()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.runCycle()
		}
	}
}

func (m *Monitor) runCycle() {
	log.Println("Starting search cycle...")

	// Get keywords
	keywords, err := m.redis.SMembers(m.ctx, RedisKeyKeywords).Result()
	if err != nil {
		log.Printf("Failed to fetch keywords: %v", err)
		return
	}

	if len(keywords) == 0 {
		log.Println("No keywords found in seeder:keywords")
		return
	}

	log.Printf("Processing %d keywords", len(keywords))

	totalFound := 0
	queuedCount := 0

	for _, keyword := range keywords {
		keywordQueued := 0
		keywordFound := m.searcher.Search(keyword, func(url string) {
			// Process URL immediately when found
			if m.processURL(url) {
				keywordQueued++
			}
		})
		totalFound += keywordFound
		queuedCount += keywordQueued
		log.Printf("Keyword %q: found=%d queued=%d", keyword, keywordFound, keywordQueued)
	}
	log.Printf("Search cycle completed. found=%d queued=%d", totalFound, queuedCount)

	// Mark seeder as ready after first successful cycle
	if err := m.redis.Set(m.ctx, RedisKeyReady, "1", 0).Err(); err != nil {
		log.Printf("Failed to set ready flag: %v", err)
	} else {
		log.Println("✓ Seeder marked as ready")
	}
}

func (m *Monitor) processURL(u string) bool {
	// Check if we should crawl this URL
	lastCrawledStr, err := m.redis.HGet(m.ctx, RedisKeyLastCrawled, u).Result()
	if err != nil && err != redis.Nil {
		log.Printf("Redis error checking %s: %v", u, err)
		return false
	}

	shouldCrawl := false
	if err == redis.Nil {
		shouldCrawl = true
	} else {
		lastCrawledTs, _ := strconv.ParseInt(lastCrawledStr, 10, 64)
		lastCrawled := time.Unix(lastCrawledTs, 0)
		if time.Since(lastCrawled) > RecrawlInterval {
			shouldCrawl = true
		}
	}

	if shouldCrawl {
		// Create crawl job
		job := crawler.CrawlJob{
			URL:   u,
			Depth: 0, // Depth 0 implies this is a seed
		}

		if err := m.queue.Push(queue.QueueURLsToCrawl, job); err != nil {
			log.Printf("Failed to push %s to queue: %v", u, err)
			return false
		}

		// Update last crawled
		if err := m.redis.HSet(m.ctx, RedisKeyLastCrawled, u, time.Now().Unix()).Err(); err != nil {
			log.Printf("warn: failed to update last crawled for %s: %v", u, err)
		}
		return true
	} else {
		// Log verbose? Might be too noisy.
		// log.Printf("Skipping %s (recently crawled)", u)
		return false
	}
}
