package filter

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// Redis key for storing simhash values
	SimhashSetKey = "filter:simhash"
)

// RedisAdapter implements the RedisClient interface using go-redis.
type RedisAdapter struct {
	client        *redis.Client
	simhashSetKey string
}

// NewRedisAdapter creates a new Redis adapter wrapping a go-redis client.
func NewRedisAdapter(client *redis.Client) *RedisAdapter {
	return NewRedisAdapterWithSimhashKey(client, SimhashSetKey)
}

// NewRedisAdapterWithSimhashKey creates a new Redis adapter with a custom simhash key.
// This allows multiple pipeline stages to keep independent semantic dedup stores.
func NewRedisAdapterWithSimhashKey(client *redis.Client, simhashSetKey string) *RedisAdapter {
	if simhashSetKey == "" {
		simhashSetKey = SimhashSetKey
	}

	return &RedisAdapter{
		client:        client,
		simhashSetKey: simhashSetKey,
	}
}

// GetSet retrieves all members of a Redis set.
// Used for loading dynamic keywords from Redis.
func (r *RedisAdapter) GetSet(ctx context.Context, key string) ([]string, error) {
	members, err := r.client.SMembers(ctx, key).Result()
	if err == redis.Nil {
		return []string{}, nil // Empty set
	}
	return members, err
}

// CheckSimhashDuplicate checks if a simhash exists within maxDistance Hamming distance.
// Uses a Redis sorted set where scores are the simhash values.
func (r *RedisAdapter) CheckSimhashDuplicate(ctx context.Context, hash uint64, maxDistance int) (bool, error) {
	// Query strategy: Use ZRANGEBYSCORE to find hashes in a range around the target hash.
	// For Hamming distance, we need to check bit differences, which is complex.
	// A practical approach: retrieve all hashes and compute Hamming distance in memory.
	// For large datasets, consider using a more sophisticated approach (e.g., LSH).

	// Get all existing hashes (this works for moderate datasets)
	// In production with millions of hashes, consider using a more scalable approach
	allHashes, err := r.client.ZRange(ctx, r.simhashSetKey, 0, -1).Result()
	if err == redis.Nil {
		return false, nil // No hashes stored yet
	}
	if err != nil {
		return false, fmt.Errorf("failed to query simhash set: %w", err)
	}

	// Check Hamming distance against each stored hash
	for _, storedHashStr := range allHashes {
		var storedHash uint64
		if _, err := fmt.Sscanf(storedHashStr, "%d", &storedHash); err != nil {
			continue // Skip malformed entries
		}

		distance := hammingDistance(hash, storedHash)
		if distance <= maxDistance {
			return true, nil // Duplicate found
		}
	}

	return false, nil
}

// AddSimhash adds a simhash to the Redis sorted set with TTL.
// The score is the hash value itself for efficient range queries.
func (r *RedisAdapter) AddSimhash(ctx context.Context, hash uint64, ttl time.Duration) error {
	// Use hash as both member and score
	hashStr := fmt.Sprintf("%d", hash)

	// Add to sorted set
	if err := r.client.ZAdd(ctx, r.simhashSetKey, redis.Z{
		Score:  float64(hash),
		Member: hashStr,
	}).Err(); err != nil {
		return fmt.Errorf("failed to add simhash: %w", err)
	}

	// Set TTL on the entire sorted set (this affects all members)
	// Note: For per-member TTLs, consider using individual keys or Redis Streams
	if err := r.client.Expire(ctx, r.simhashSetKey, ttl).Err(); err != nil {
		return fmt.Errorf("failed to set TTL on simhash set: %w", err)
	}

	return nil
}

// hammingDistance calculates the Hamming distance between two uint64 values.
func hammingDistance(a, b uint64) int {
	xor := a ^ b
	distance := 0
	for xor != 0 {
		distance += int(xor & 1)
		xor >>= 1
	}
	return distance
}
