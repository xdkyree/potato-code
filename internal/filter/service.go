package filter

import (
	"context"
	"fmt"
	"log"
	"sync/atomic"
	"time"
)

// FilterService orchestrates the three-stage filtering pipeline.
type FilterService struct {
	keywordMatcher *KeywordMatcher
	hazmatFilter   *HazmatFilter
	dedupFilter    *DedupFilter
	redisClient    RedisClient
	skipDedup      bool // Skip deduplication stage (useful for cleanup operations)

	// Atomic counters - safe to read concurrently without a mutex
	processed      atomic.Int64
	droppedKeyword atomic.Int64
	droppedHazmat  atomic.Int64
	droppedDedup   atomic.Int64
}

// Config holds configuration for the FilterService.
type Config struct {
	HazmatFilePath     string        // Path to hazmat terms file
	DynamicKeywordsKey string        // Redis key for dynamic keywords set
	CriticalKeywords   []string      // Hardcoded critical keywords
	SimhashTTL         time.Duration // TTL for simhash entries
}

// NewFilterService creates a new filter service with all three filters initialized.
func NewFilterService(redisClient RedisClient, config Config, fileLoader FileLoader) (*FilterService, error) {
	// Initialize keyword matcher
	keywordMatcher := NewKeywordMatcher()

	// Load dynamic keywords from Redis
	var dynamicKeywords []string
	if config.DynamicKeywordsKey != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		keywords, err := redisClient.GetSet(ctx, config.DynamicKeywordsKey)
		if err != nil {
			log.Printf("⚠ Warning: Failed to load dynamic keywords from Redis: %v", err)
			// Continue with just critical keywords
		} else {
			dynamicKeywords = keywords
			if len(dynamicKeywords) == 0 {
				log.Printf("⚠ Warning: Dynamic keywords key %q is empty - filter dynamic slot inactive. Set FILTER_DYNAMIC_KEYWORDS_KEY or SADD keywords to it.", config.DynamicKeywordsKey)
			} else {
				log.Printf("✓ Loaded %d dynamic keywords from Redis", len(dynamicKeywords))
			}
		}
	}

	// Initialize keyword matcher with both critical and dynamic keywords
	if err := keywordMatcher.Initialize(config.CriticalKeywords, dynamicKeywords); err != nil {
		return nil, fmt.Errorf("failed to initialize keyword matcher: %w", err)
	}
	log.Printf("✓ Keyword matcher initialized with %d critical + %d dynamic keywords",
		len(config.CriticalKeywords), len(dynamicKeywords))

	// Initialize hazmat filter
	hazmatFilter := NewHazmatFilter()
	if config.HazmatFilePath != "" {
		if err := hazmatFilter.LoadTermsFromFile(config.HazmatFilePath, fileLoader); err != nil {
			return nil, fmt.Errorf("failed to load hazmat terms: %w", err)
		}
		log.Printf("✓ Hazmat filter loaded %d terms from %s",
			hazmatFilter.TermCount(), config.HazmatFilePath)
	}

	// Initialize deduplication filter
	dedupFilter := NewDedupFilter(redisClient, config.SimhashTTL)
	log.Printf("✓ Deduplication filter initialized (TTL: %v)", config.SimhashTTL)

	return &FilterService{
		keywordMatcher: keywordMatcher,
		hazmatFilter:   hazmatFilter,
		dedupFilter:    dedupFilter,
		redisClient:    redisClient,
	}, nil
}

// Evaluate runs the content through the three-stage filtering pipeline.
// The pipeline executes sequentially and short-circuits on the first rejection:
//  1. Keyword allow-list (if no keywords match, drop)
//  2. Hazmat block-list (if hazmat terms found, drop)
//  3. Semantic deduplication (if duplicate, drop)
//
// Returns FilterResult indicating whether to process the content and the reason for rejection.
func (f *FilterService) Evaluate(ctx context.Context, text string) FilterResult {
	start := time.Now()

	// Stage 1: Keyword Allow-list
	log.Printf("→ Filter Stage 1: Checking keyword allow-list...")
	hasKeywords := f.keywordMatcher.HasMatch(text)
	matches := f.keywordMatcher.GetMatches(text)

	if !hasKeywords {
		elapsed := time.Since(start)
		log.Printf("✗ Filter Stage 1: No critical keywords found (%.2fms)",
			elapsed.Seconds()*1000)
		f.droppedKeyword.Add(1)
		return FilterResult{
			ShouldProcess:   false,
			DropReason:      "no critical keywords found",
			MatchedKeywords: matches,
			HazmatTerm:      "",
		}
	}

	// Log matched keywords for visibility
	log.Printf("✓ Filter Stage 1: Keywords matched: %v (%.2fms)",
		matches, time.Since(start).Seconds()*1000)

	// Stage 2: Hazmat Block-list
	stage2Start := time.Now()
	log.Printf("→ Filter Stage 2: Checking hazmat block-list...")
	hasHazmat, hazmatTerm := f.hazmatFilter.ContainsHazmatTerm(text)
	if hasHazmat {
		elapsed := time.Since(start)
		log.Printf("✗ Filter Stage 2: Contains hazmat term: '%s' (%.2fms)",
			hazmatTerm, elapsed.Seconds()*1000)
		f.droppedHazmat.Add(1)
		return FilterResult{
			ShouldProcess:   false,
			DropReason:      fmt.Sprintf("contains hazmat term: %s", hazmatTerm),
			MatchedKeywords: matches,
			HazmatTerm:      hazmatTerm,
		}
	}
	log.Printf("✓ Filter Stage 2: No hazmat terms (%.2fms)",
		time.Since(stage2Start).Seconds()*1000)

	// Stage 3: Semantic Deduplication
	if !f.skipDedup {
		stage3Start := time.Now()
		log.Printf("→ Filter Stage 3: Checking semantic deduplication...")
		isDuplicate, reason := f.dedupFilter.CheckDuplicate(ctx, text)
		if isDuplicate {
			elapsed := time.Since(start)
			log.Printf("✗ Filter Stage 3: %s (%.2fms)", reason, elapsed.Seconds()*1000)
			f.droppedDedup.Add(1)
			return FilterResult{
				ShouldProcess:   false,
				DropReason:      reason,
				MatchedKeywords: matches,
				HazmatTerm:      "",
			}
		}
		log.Printf("✓ Filter Stage 3: Novel content, hash stored (%.2fms)",
			time.Since(stage3Start).Seconds()*1000)
	} else {
		log.Printf("→ Filter Stage 3: Deduplication SKIPPED (disabled)")
	}

	// All filters passed
	elapsed := time.Since(start)
	log.Printf("✓ All filters passed - content approved for LLM processing (total: %.2fms)",
		elapsed.Seconds()*1000)

	f.processed.Add(1)
	return FilterResult{
		ShouldProcess:   true,
		DropReason:      "",
		MatchedKeywords: matches,
		HazmatTerm:      "",
	}
}

// EvaluateURL performs a lightweight hazmat-only check on URL text.
// This is intended as a fast pre-filter before fetching content.
func (f *FilterService) EvaluateURL(url string) FilterResult {
	hasHazmat, hazmatTerm := f.hazmatFilter.ContainsHazmatTermInURL(url)
	if hasHazmat {
		f.droppedHazmat.Add(1)
		return FilterResult{
			ShouldProcess:   false,
			DropReason:      fmt.Sprintf("url contains hazmat term: %s", hazmatTerm),
			MatchedKeywords: nil,
			HazmatTerm:      hazmatTerm,
		}
	}

	return FilterResult{
		ShouldProcess:   true,
		DropReason:      "",
		MatchedKeywords: nil,
		HazmatTerm:      "",
	}
}

// SetSkipDedup enables or disables the deduplication stage.
// Useful for cleanup operations where deduplication is not needed.
func (f *FilterService) SetSkipDedup(skip bool) {
	f.skipDedup = skip
}

// Stats returns runtime statistics about the filter service.
func (f *FilterService) Stats() map[string]interface{} {
	processed := f.processed.Load()
	droppedKeyword := f.droppedKeyword.Load()
	droppedHazmat := f.droppedHazmat.Load()
	droppedDedup := f.droppedDedup.Load()
	total := processed + droppedKeyword + droppedHazmat + droppedDedup

	dedupHitRate := 0.0
	if total > 0 {
		dedupHitRate = float64(droppedDedup) / float64(total)
	}

	return map[string]interface{}{
		"hazmat_terms_loaded": f.hazmatFilter.TermCount(),
		"keyword_count":       f.keywordMatcher.KeywordCount(),
		"skip_dedup":          f.skipDedup,
		"processed":           processed,
		"dropped_keyword":     droppedKeyword,
		"dropped_hazmat":      droppedHazmat,
		"dropped_dedup":       droppedDedup,
		"total_evaluated":     total,
		"dedup_hit_rate":      dedupHitRate,
	}
}
