package config

import (
	"os"
	"strconv"
	"time"
)

// CriticalThreatKeywords contains keywords used for threat content pre-filtering
var CriticalThreatKeywords = []string{
	"ddos", "ransomware", "botnet", "exploit", "malware", "phishing",
	"c2", "c&c", "0day", "zero-day", "backdoor", "trojan", "rat",
	"credential", "dump", "leak", "breach", "stolen", "hacked",
	"bitcoin", "btc", "monero", "crypto", "escrow",
	"carding", "cvv", "fullz", "dumps", "bins",
}

// Config holds all configuration for the pipeline components.
type Config struct {
	Filter FilterConfig
}

// FilterConfig holds filter-specific settings.
type FilterConfig struct {
	HazmatFilePath     string        // Path to hazmat terms file
	DynamicKeywordsKey string        // Redis key for dynamic keywords set
	SimhashTTL         time.Duration // TTL for simhash entries in Redis
}

// Load reads configuration from environment variables with sensible defaults.
func Load() Config {
	return Config{
		Filter: FilterConfig{
			HazmatFilePath:     GetEnv("FILTER_HAZMAT_FILE", "hazmat_terms.txt"),
			DynamicKeywordsKey: GetEnv("FILTER_DYNAMIC_KEYWORDS_KEY", "filter:dynamic_keywords"),
			SimhashTTL:         getEnvDuration("FILTER_SIMHASH_TTL", 7*24*time.Hour),
		},
	}
}

// GetEnv retrieves an environment variable or returns a default value.
func GetEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

// getEnvInt retrieves an integer environment variable or returns a default value.
func getEnvInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if intVal, err := strconv.Atoi(value); err == nil {
			return intVal
		}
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
