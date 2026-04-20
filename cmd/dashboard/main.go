package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/hitl"
	"github.com/kyree/darkweb-intel-pipeline/internal/queue"
	"github.com/redis/go-redis/v9"
)

type server struct {
	store           *hitl.Store
	redis           *redis.Client // optional; nil if REDIS_URL not set
	llmTable        string
	screenshotTable string
	reviewTable     string
	allowedOrigins  map[string]struct{}
	staticDir       string
}

func main() {
	clickhouseDSN, err := config.GetRequiredEnv("CLICKHOUSE_DSN")
	if err != nil {
		log.Fatal(err)
	}

	addr := config.GetEnv("HITL_ADDR", ":8090")
	llmTable := config.GetEnv("CLICKHOUSE_LLM_TABLE", "llm_extracted")
	screenshotTable := config.GetEnv("CLICKHOUSE_SCREENSHOT_TABLE", "screenshots")
	reviewTable := config.GetEnv("CLICKHOUSE_HITL_TABLE", "hitl_reviews")
	staticDir := config.GetEnv("HITL_STATIC_DIR", "web/dashboard/dist")
	allowedOrigins := parseCSVSet(config.GetEnv("HITL_ALLOWED_ORIGINS", "http://localhost:5173,http://localhost:8090"))

	store, err := hitl.NewStore(clickhouseDSN)
	if err != nil {
		log.Fatalf("Failed to connect to ClickHouse: %v", err)
	}
	defer store.Close()

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()

	if err := store.EnsureTable(ctx, reviewTable); err != nil {
		log.Fatalf("Failed to ensure review table: %v", err)
	}

	// Redis is optional - stats endpoint degrades gracefully if not configured.
	var redisClient *redis.Client
	if client, usedURL := connectRedisForStats(); client != nil {
		redisClient = client
		log.Printf("Connected to Redis for queue stats (%s)", usedURL)
		defer redisClient.Close()
	} else {
		log.Printf("WARNING: Redis unavailable; queue stats will be unavailable")
	}

	s := &server{
		store:           store,
		redis:           redisClient,
		llmTable:        llmTable,
		screenshotTable: screenshotTable,
		reviewTable:     reviewTable,
		allowedOrigins:  allowedOrigins,
		staticDir:       staticDir,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.withCORS(s.handleHealth))
	mux.HandleFunc("/api/stats", s.withCORS(s.handleStats))
	mux.HandleFunc("/api/reviews", s.withCORS(s.handleReviews))
	mux.HandleFunc("/api/screenshot", s.withCORS(s.handleScreenshot))
	mux.HandleFunc("/", s.withCORS(s.handleStatic))

	log.Printf("HITL dashboard listening on %s", addr)
	log.Printf("Serving static files from %s", staticDir)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

func connectRedisForStats() (*redis.Client, string) {
	candidates := []string{}

	if redisURL := strings.TrimSpace(os.Getenv("REDIS_URL")); redisURL != "" {
		candidates = append(candidates, redisURL)
		// Common misconfiguration in containers: REDIS_URL=redis://localhost:6379.
		if strings.Contains(redisURL, "localhost") || strings.Contains(redisURL, "127.0.0.1") {
			candidates = append(candidates, "redis://redis:6379")
		}
	} else {
		candidates = append(candidates,
			"redis://redis:6379",
			"redis://localhost:6379",
		)
	}

	for _, redisURL := range dedupStrings(candidates) {
		opts, err := redis.ParseURL(redisURL)
		if err != nil {
			log.Printf("WARNING: invalid Redis URL %q: %v", redisURL, err)
			continue
		}

		client := redis.NewClient(opts)
		if err := client.Ping(context.Background()).Err(); err != nil {
			log.Printf("WARNING: Redis ping failed for %s: %v", redisURL, err)
			_ = client.Close()
			continue
		}

		return client, redisURL
	}

	return nil, ""
}

func dedupStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func parseCSVSet(raw string) map[string]struct{} {
	out := make(map[string]struct{})
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out[part] = struct{}{}
		}
	}
	return out
}

func (s *server) withCORS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			if _, ok := s.allowedOrigins[origin]; ok {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
			}
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next(w, r)
	}
}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	// ClickHouse table counts
	counts, err := s.store.GetTableCounts(ctx)
	if err != nil {
		log.Printf("stats: GetTableCounts error: %v", err)
		counts = &hitl.TableCounts{}
	}

	// Redis stats
	type int64Ptr = *int64

	queues := map[string]int64Ptr{
		"urls_to_crawl":     nil,
		"files_to_extract":  nil,
		"raw_to_llm":        nil,
		"llm_to_screenshot": nil,
	}
	retries := map[string]int64Ptr{
		"urls_to_crawl":     nil,
		"files_to_extract":  nil,
		"raw_to_llm":        nil,
		"llm_to_screenshot": nil,
	}
	dedup := map[string]int64Ptr{
		"crawled_urls":         nil,
		"crawled_content_hash": nil,
		"extract_queued":       nil,
		"llm_queued":           nil,
		"llm_processed":        nil,
		"screenshot_queued":    nil,
		"screenshot_processed": nil,
	}

	if s.redis != nil {
		// urls_to_crawl, files_to_extract, llm_to_screenshot are regular lists (LLEN)
		listQueueKeys := map[string]string{
			"urls_to_crawl":     queue.QueueURLsToCrawl,
			"files_to_extract":  queue.QueueFilesToExtract,
			"llm_to_screenshot": queue.QueueLLMToScreenshot,
		}
		for k, rk := range listQueueKeys {
			n, e := s.redis.LLen(ctx, rk).Result()
			if e == nil {
				v := n
				queues[k] = &v
			}
		}
		// raw_to_llm is a priority queue (sorted set), use ZCARD
		if n, e := s.redis.ZCard(ctx, queue.QueueRawToLLM).Result(); e == nil {
			v := n
			queues["raw_to_llm"] = &v
		}
		retryKeys := map[string]string{
			"urls_to_crawl":     queue.RetryURLsToCrawl,
			"files_to_extract":  queue.RetryFilesToExtract,
			"raw_to_llm":        queue.RetryRawToLLM,
			"llm_to_screenshot": queue.RetryLLMToScreenshot,
		}
		for k, rk := range retryKeys {
			n, e := s.redis.ZCard(ctx, rk).Result()
			if e == nil {
				v := n
				retries[k] = &v
			}
		}
		dedupKeys := map[string]string{
			"crawled_urls":         queue.SetCrawledURLs,
			"crawled_content_hash": queue.SetCrawledContentHash,
			"extract_queued":       queue.SetExtractQueued,
			"llm_queued":           queue.SetLLMQueued,
			"llm_processed":        queue.SetLLMProcessed,
			"screenshot_queued":    queue.SetScreenshotQueued,
			"screenshot_processed": queue.SetScreenshotProcessed,
		}
		for k, rk := range dedupKeys {
			n, e := s.redis.SCard(ctx, rk).Result()
			if e == nil {
				v := n
				dedup[k] = &v
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"clickhouse": counts,
		"queues":     queues,
		"retries":    retries,
		"dedup":      dedup,
	})
}

func (s *server) handleReviews(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.handleListReviews(w, r)
	case http.MethodPost:
		s.handleUpsertReview(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *server) handleListReviews(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := parseInt(q.Get("limit"), 50)
	offset := parseInt(q.Get("offset"), 0)
	status := q.Get("label_status")
	if status == "" {
		status = "unreviewed"
	}
	itemTypes := splitCSV(q.Get("item_type"))
	search := strings.TrimSpace(q.Get("q"))

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	rows, err := s.store.ListReviewItems(ctx, s.llmTable, s.screenshotTable, s.reviewTable, hitl.ListOptions{
		ItemTypes: itemTypes,
		Status:    status,
		Search:    search,
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"items": rows})
}

func (s *server) handleUpsertReview(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var in hitl.ReviewUpsertRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	if err := hitl.ValidateReview(in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := s.store.UpsertReview(ctx, s.reviewTable, in); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "saved"})
}

func (s *server) handleScreenshot(w http.ResponseWriter, r *http.Request) {
	targetURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if targetURL == "" {
		http.Error(w, "url query parameter is required", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	blob, format, err := s.store.GetLatestScreenshot(ctx, s.screenshotTable, targetURL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if len(blob) == 0 {
		http.Error(w, "screenshot not found", http.StatusNotFound)
		return
	}

	contentType := "image/jpeg"
	if strings.EqualFold(format, "png") {
		contentType = "image/png"
	}
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write(blob)
}

func (s *server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == "/healthz" {
		http.NotFound(w, r)
		return
	}

	if _, err := os.Stat(s.staticDir); err != nil {
		http.Error(w, "static assets directory not found", http.StatusServiceUnavailable)
		return
	}

	// URL paths are absolute (start with '/'). Trim the leading slash so Join keeps staticDir.
	cleanURLPath := filepath.Clean("/" + r.URL.Path)
	requested := filepath.Join(s.staticDir, strings.TrimPrefix(cleanURLPath, "/"))
	if strings.HasSuffix(r.URL.Path, "/") {
		requested = filepath.Join(s.staticDir, "index.html")
	}

	if st, err := os.Stat(requested); err == nil && !st.IsDir() {
		if strings.HasSuffix(requested, ".html") {
			// Keep entry HTML fresh so clients discover the latest hashed JS/CSS assets.
			w.Header().Set("Cache-Control", "no-store")
		}
		http.ServeFile(w, r, requested)
		return
	}

	indexPath := filepath.Join(s.staticDir, "index.html")
	if _, err := os.Stat(indexPath); errors.Is(err, os.ErrNotExist) {
		http.Error(w, "index.html missing", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, indexPath)
}

func parseInt(raw string, def int) int {
	if strings.TrimSpace(raw) == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
