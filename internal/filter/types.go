package filter

import (
	"context"
	"time"
)

// FilterResult represents the outcome of the filtering pipeline.
type FilterResult struct {
	ShouldProcess    bool     // Whether the content should proceed to LLM processing
	DropReason       string   // Human-readable reason for rejection (empty if ShouldProcess=true)
	MatchedKeywords  []string // Keywords that matched in stage 1 (empty if no match or dropped)
	HazmatTerm       string   // Specific hazmat term that triggered stage 2 block (empty if none)
}

// FileLoader abstracts file reading for testability.
type FileLoader interface {
	ReadFile(path string) ([]byte, error)
}

// RedisClient abstracts Redis operations for testability.
type RedisClient interface {
	// GetSet retrieves all members of a Redis set (for dynamic keywords)
	GetSet(ctx context.Context, key string) ([]string, error)
	
	// CheckSimhashDuplicate checks if a simhash exists within maxDistance Hamming distance
	CheckSimhashDuplicate(ctx context.Context, hash uint64, maxDistance int) (bool, error)
	
	// AddSimhash adds a simhash to the deduplication store with TTL
	AddSimhash(ctx context.Context, hash uint64, ttl time.Duration) error
}
