package seeder

import (
	"context"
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

func NewMonitor(redisURL string, torConfig torhttp.ClientConfig, checkInterval time.Duration) (*Monitor, error) {
	// Redis client for seeder state
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, err
	}
	rdb := redis.NewClient(opts)

	// Queue client for pushing jobs
	qClient, err := queue.NewClient(redisURL)
	if err != nil {
		return nil, err
	}

	// Tor client
	torClient, err := torhttp.NewTorHTTPClient(torConfig)
	if err != nil {
		return nil, err
	}

	return &Monitor{
		redis:    rdb,
		queue:    qClient,
		searcher: NewSearcher(torClient),
		ctx:      context.Background(),
		interval: checkInterval,
	}, nil
}

func (m *Monitor) Start() {
	log.Println("Starting Seeder Monitor...")
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()

	// Initial run
	m.runCycle()

	for range ticker.C {
		m.runCycle()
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

	log.Printf("Processing %d keywords: %v", len(keywords), keywords)

	for _, keyword := range keywords {
		log.Printf("Searching for keyword: %s", keyword)
		m.searcher.Search(keyword, func(url string) {
			// Process URL immediately when found
			m.processURL(url)
		})
	}
	log.Println("Search cycle completed.")

	// Mark seeder as ready after first successful cycle
	if err := m.redis.Set(m.ctx, RedisKeyReady, "1", 0).Err(); err != nil {
		log.Printf("Failed to set ready flag: %v", err)
	} else {
		log.Println("✓ Seeder marked as ready")
	}
}

func (m *Monitor) processURL(u string) {
	// Check if we should crawl this URL
	lastCrawledStr, err := m.redis.HGet(m.ctx, RedisKeyLastCrawled, u).Result()
	if err != nil && err != redis.Nil {
		log.Printf("Redis error checking %s: %v", u, err)
		return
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
		log.Printf("Queueing %s for crawl", u)

		// Create crawl job
		job := crawler.CrawlJob{
			URL:   u,
			Depth: 0, // Depth 0 implies this is a seed
		}

		// Push to queue
		// Using the JSON marshal manually as Push expects interface{} but queue.Client uses json.Marshal
		// Wait, queue.Push does json.Marshal internally.
		if err := m.queue.Push(queue.QueueURLsToCrawl, job); err != nil {
			log.Printf("Failed to push %s to queue: %v", u, err)
			return
		}

		// Update last crawled
		m.redis.HSet(m.ctx, RedisKeyLastCrawled, u, time.Now().Unix())
	} else {
		// Log verbose? Might be too noisy.
		// log.Printf("Skipping %s (recently crawled)", u)
	}
}
