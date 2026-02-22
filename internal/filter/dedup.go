package filter

import (
	"context"
	"fmt"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/contenthash"
)

const (
	// HammingDistanceThreshold is the maximum Hamming distance for considering content as duplicate.
	// A distance of 3 or less indicates near-identical content (99%+ similar).
	HammingDistanceThreshold = 3

	// DefaultTTL is the default time-to-live for simhash entries in Redis (7 days).
	DefaultTTL = 7 * 24 * time.Hour
)

// DedupFilter performs semantic deduplication using simhash and Redis.
type DedupFilter struct {
	redisClient RedisClient
	ttl         time.Duration
}

// NewDedupFilter creates a new deduplication filter.
func NewDedupFilter(redisClient RedisClient, ttl time.Duration) *DedupFilter {
	if ttl == 0 {
		ttl = DefaultTTL
	}
	return &DedupFilter{
		redisClient: redisClient,
		ttl:         ttl,
	}
}

// CheckDuplicate checks if the content is a duplicate using simhash.
// Returns (isDuplicate, reason) where isDuplicate=true if content matches existing hashes.
// If the content is novel, it stores the hash in Redis for future comparisons.
func (d *DedupFilter) CheckDuplicate(ctx context.Context, text string) (bool, string) {
	// Generate simhash for the content
	hash := contenthash.GenerateSimHash(text)
	hashUint64 := uint64(hash)

	// Check if a similar hash exists in Redis
	exists, err := d.redisClient.CheckSimhashDuplicate(ctx, hashUint64, HammingDistanceThreshold)
	if err != nil {
		// Log error but don't block processing (fail open)
		return false, fmt.Sprintf("dedup check error: %v", err)
	}

	if exists {
		return true, fmt.Sprintf("duplicate content (hamming distance <= %d)", HammingDistanceThreshold)
	}

	// Novel content - store the hash for future comparisons
	if err := d.redisClient.AddSimhash(ctx, hashUint64, d.ttl); err != nil {
		// Log error but continue processing (fail open)
		// The content is novel, so we should process it even if we can't store the hash
		return false, ""
	}

	return false, "" // Novel content, should process
}

// ComputeSimhash generates a simhash for the given text.
// This is exposed for testing and debugging purposes.
func (d *DedupFilter) ComputeSimhash(text string) uint64 {
	return uint64(contenthash.GenerateSimHash(text))
}
