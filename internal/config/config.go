package config

import (
	"os"
	"strconv"
	"time"
)

// Config holds all configuration for the pipeline components.
type Config struct {
	Tor        TorConfig
	Scraper    ScraperConfig
	Translator TranslatorConfig
	OpenCTI    OpenCTIConfig
}

// TorConfig holds Tor SOCKS5 proxy configuration.
type TorConfig struct {
	SocksHost string
	SocksPort int
	UserAgent string
}

// ScraperConfig holds scraper-specific settings.
type ScraperConfig struct {
	Workers   int
	Timeout   time.Duration
	InputFile string
	OutputDir string
}

// TranslatorConfig holds translator-specific settings.
type TranslatorConfig struct {
	APIURL     string // LibreTranslate API URL
	TargetLang string // Target language code (e.g., "en")
	InputDir   string // Directory to read parsed files from
	OutputDir  string // Directory to write translated files to
	BatchSize  int    // Number of texts to translate in one batch
}

// OpenCTIConfig holds OpenCTI API configuration.
type OpenCTIConfig struct {
	URL   string
	Token string
}

// Load reads configuration from environment variables with sensible defaults.
func Load() Config {
	return Config{
		Tor: TorConfig{
			SocksHost: getEnv("TOR_SOCKS_HOST", "127.0.0.1"),
			SocksPort: getEnvInt("TOR_SOCKS_PORT", 9050),
			UserAgent: getEnv("TOR_USER_AGENT", "Mozilla/5.0 (Windows NT 10.0; rv:102.0) Gecko/20100101 Firefox/102.0"),
		},
		Scraper: ScraperConfig{
			Workers:   getEnvInt("SCRAPER_WORKERS", 5),
			Timeout:   getEnvDuration("SCRAPER_TIMEOUT", 60*time.Second),
			InputFile: getEnv("SCRAPER_INPUT", "targets.txt"),
			OutputDir: getEnv("SCRAPER_OUTPUT", "data/raw"),
		},
		Translator: TranslatorConfig{
			APIURL:     getEnv("TRANSLATOR_API_URL", "http://libretranslate:5000"),
			TargetLang: getEnv("TRANSLATOR_TARGET_LANG", "en"),
			InputDir:   getEnv("TRANSLATOR_INPUT", "data/parsed"),
			OutputDir:  getEnv("TRANSLATOR_OUTPUT", "data/translated"),
			BatchSize:  getEnvInt("TRANSLATOR_BATCH_SIZE", 10),
		},
		OpenCTI: OpenCTIConfig{
			URL:   getEnv("OPENCTI_URL", "http://localhost:8080"),
			Token: getEnv("OPENCTI_TOKEN", ""),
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

// getEnv is deprecated, use GetEnv instead.
func getEnv(key, defaultValue string) string {
	return GetEnv(key, defaultValue)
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
