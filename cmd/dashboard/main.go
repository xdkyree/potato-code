package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/hitl"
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
	clickhouseDSN := os.Getenv("CLICKHOUSE_DSN")
	if clickhouseDSN == "" {
		log.Fatal("CLICKHOUSE_DSN environment variable is required")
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

	if err := store.EnsureTable(context.Background(), reviewTable); err != nil {
		log.Fatalf("Failed to ensure review table: %v", err)
	}

	// Redis is optional — stats endpoint degrades gracefully if not configured.
	var redisClient *redis.Client
	if redisURL := os.Getenv("REDIS_URL"); redisURL != "" {
		opts, rerr := redis.ParseURL(redisURL)
		if rerr != nil {
			log.Printf("WARNING: invalid REDIS_URL, queue stats will be unavailable: %v", rerr)
		} else {
			redisClient = redis.NewClient(opts)
			if perr := redisClient.Ping(context.Background()).Err(); perr != nil {
				log.Printf("WARNING: Redis ping failed, queue stats will be unavailable: %v", perr)
				redisClient = nil
			} else {
				log.Printf("Connected to Redis for queue stats")
				defer redisClient.Close()
			}
		}
	} else {
		log.Printf("REDIS_URL not set; queue stats will be unavailable")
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

	// Redis stats — nil-safe helpers
	type int64Ptr = *int64
	nullInt := func(n int64) int64Ptr { v := n; return &v }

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
			"urls_to_crawl":     "queue:urls_to_crawl",
			"files_to_extract":  "queue:files_to_extract",
			"llm_to_screenshot": "queue:llm_to_screenshot",
		}
		for k, rk := range listQueueKeys {
			n, e := s.redis.LLen(ctx, rk).Result()
			if e == nil {
				v := n
				queues[k] = &v
			}
		}
		// raw_to_llm is a priority queue (sorted set), use ZCARD
		if n, e := s.redis.ZCard(ctx, "queue:raw_to_llm").Result(); e == nil {
			v := n
			queues["raw_to_llm"] = &v
		}
		retryKeys := map[string]string{
			"urls_to_crawl":     "retry:urls_to_crawl",
			"files_to_extract":  "retry:files_to_extract",
			"raw_to_llm":        "retry:raw_to_llm",
			"llm_to_screenshot": "retry:llm_to_screenshot",
		}
		for k, rk := range retryKeys {
			n, e := s.redis.ZCard(ctx, rk).Result()
			if e == nil {
				v := n
				retries[k] = &v
			}
		}
		dedupKeys := map[string]string{
			"crawled_urls":         "set:crawled_urls",
			"crawled_content_hash": "set:crawled_content_hash",
			"extract_queued":       "set:extract_queued",
			"llm_queued":           "set:llm_queued",
			"llm_processed":        "set:llm_processed",
			"screenshot_queued":    "set:screenshot_queued",
			"screenshot_processed": "set:screenshot_processed",
		}
		for k, rk := range dedupKeys {
			n, e := s.redis.SCard(ctx, rk).Result()
			if e == nil {
				v := n
				dedup[k] = &v
			}
		}
		_ = nullInt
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

	requested := filepath.Join(s.staticDir, filepath.Clean(r.URL.Path))
	if strings.HasSuffix(r.URL.Path, "/") {
		requested = filepath.Join(s.staticDir, "index.html")
	}

	if st, err := os.Stat(requested); err == nil && !st.IsDir() {
		http.ServeFile(w, r, requested)
		return
	}

	indexPath := filepath.Join(s.staticDir, "index.html")
	if _, err := os.Stat(indexPath); errors.Is(err, os.ErrNotExist) {
		http.Error(w, "index.html missing", http.StatusServiceUnavailable)
		return
	}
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
