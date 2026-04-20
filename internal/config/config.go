package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// DefaultUserAgent is the browser user-agent string used across all HTTP clients.
const DefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; rv:91.0) Gecko/20100101 Firefox/91.0"

// Config holds all configuration for the pipeline components.
type Config struct {
	Filter FilterConfig
}

// FilterConfig holds filter-specific settings.
type FilterConfig struct {
	HazmatFilePath       string        // Path to hazmat terms file
	CriticalKeywordsFile string        // Path to critical-keywords.txt
	DynamicKeywordsKey   string        // Redis key for dynamic keywords set
	SimhashTTL           time.Duration // TTL for simhash entries in Redis
}

// Load reads configuration from environment variables with sensible defaults.
func Load() Config {
	return Config{
		Filter: FilterConfig{
			HazmatFilePath:       GetEnv("FILTER_HAZMAT_FILE", "data/hazmat_terms.txt"),
			CriticalKeywordsFile: GetEnv("CRITICAL_KEYWORDS_FILE", "data/critical-keywords.txt"),
			DynamicKeywordsKey:   GetEnv("FILTER_DYNAMIC_KEYWORDS_KEY", "seeder:keywords"),
			SimhashTTL:           GetEnvDuration("FILTER_SIMHASH_TTL", 7*24*time.Hour),
		},
	}
}

// LoadKeywordsFromFile reads a keywords file and returns a slice of keywords.
// Lines starting with '#' and blank lines are ignored.
func LoadKeywordsFromFile(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open keywords file %s: %w", path, err)
	}
	defer f.Close()

	var keywords []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		keywords = append(keywords, strings.ToLower(line))
	}
	return keywords, scanner.Err()
}

// GetEnv retrieves an environment variable or returns a default value.
func GetEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

// GetRequiredEnv retrieves an environment variable or returns an error if it is unset.
func GetRequiredEnv(key string) (string, error) {
	value := os.Getenv(key)
	if value == "" {
		return "", fmt.Errorf("%s environment variable is required", key)
	}
	return value, nil
}

// GetEnvInt retrieves an integer environment variable or returns a default value.
func GetEnvInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			return parsed
		}
	}
	return defaultValue
}

// GetEnvDuration retrieves a duration environment variable or returns a default value.
func GetEnvDuration(key string, defaultValue time.Duration) time.Duration {
	if value := os.Getenv(key); value != "" {
		if duration, err := time.ParseDuration(value); err == nil {
			return duration
		}
	}
	return defaultValue
}
