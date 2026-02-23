package config

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"time"
)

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
			SimhashTTL:           getEnvDuration("FILTER_SIMHASH_TTL", 7*24*time.Hour),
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

// getEnvDuration retrieves a duration environment variable or returns a default value.
func getEnvDuration(key string, defaultValue time.Duration) time.Duration {
	if value := os.Getenv(key); value != "" {
		if duration, err := time.ParseDuration(value); err == nil {
			return duration
		}
	}
	return defaultValue
}
