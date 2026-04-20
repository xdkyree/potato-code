package main

import (
	"context"
	"log"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
	"github.com/kyree/darkweb-intel-pipeline/internal/seeder"
	"github.com/kyree/darkweb-intel-pipeline/internal/torhttp"
)

func main() {
	log.Println("Starting Seeder Service...")

	// 1. Config
	redisURL := config.GetEnv("REDIS_URL", "redis://redis:6379")
	torHost := config.GetEnv("TOR_SOCKS_HOST", "tor")
	torPortStr := config.GetEnv("TOR_SOCKS_PORT", "9050")
	torPort, err := strconv.Atoi(torPortStr)
	if err != nil {
		log.Fatalf("invalid TOR_SOCKS_PORT %q: %v", torPortStr, err)
	}

	checkIntervalStr := config.GetEnv("SEEDER_INTERVAL", "1h")
	checkInterval, err := time.ParseDuration(checkIntervalStr)
	if err != nil {
		log.Printf("Invalid interval %s, using default 1h", checkIntervalStr)
		checkInterval = 1 * time.Hour
	}

	torConfig := torhttp.ClientConfig{
		SocksHost: torHost,
		SocksPort: torPort,
		UserAgent: config.DefaultUserAgent,
		Timeout:   60 * time.Second,
	}

	// 2. Create Monitor with retry logic
	enginesFile := config.GetEnv("SEEDER_ENGINES_FILE", "/app/data/seeder-engines.txt")
	var monitor *seeder.Monitor
	maxRetries := 10
	retryDelay := 2 * time.Second

	for i := 0; i < maxRetries; i++ {
		var err error
		monitor, err = seeder.NewMonitor(redisURL, torConfig, checkInterval, enginesFile)
		if err == nil {
			break
		}

		if i < maxRetries-1 {
			log.Printf("Failed to create monitor (attempt %d/%d): %v", i+1, maxRetries, err)
			log.Printf("Retrying in %v...", retryDelay)
			time.Sleep(retryDelay)
			retryDelay *= 2 // Exponential backoff
		} else {
			log.Fatalf("Failed to create monitor after %d attempts: %v", maxRetries, err)
		}
	}

	log.Println("✓ Monitor created successfully")

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()

	// 3. Start
	go monitor.Start(ctx)
	<-ctx.Done()
	log.Println("Seeder shutting down...")
}
