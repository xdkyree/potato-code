# Dark Web Intel Pipeline

**Distributed, queue-based dark web intelligence collection system**

Automatically discovers, scrapes, and analyzes .onion sites with multiple workers at each stage.

## 🚀 Quick Start

```bash
# 1. Start infrastructure
docker-compose up -d redis tor ollama libretranslate

# 2. Add initial URLs to targets.txt
echo "http://example.onion" > targets.txt

# 3. Seed the queue
./seed-queue.sh

# 4. Start all workers (16 workers total)
docker-compose up -d

# 5. Monitor progress
./monitor-queues.sh
```

## 🏗️ Architecture

**Queue-Based Event-Driven System** with Redis orchestration:

```
┌─────────────────┐
│  Redis Queues   │ ← Seed URLs
└────────┬────────┘
         ↓
   [Crawler × 3] → Discover new .onion links
         ↓
   [Scraper × 5] → Fetch page content via Tor
         ↓
   [Parser × 3] → Extract forum structure
         ↓
   [Translator × 2] → Translate to English
         ↓
   [Extractor × 2] → Extract intelligence + Discover URLs
         ↓
   [LLM Analyzer × 1] → Generate insights
```

### Key Features

- ✅ **Multiple workers per stage** - Parallel processing
- ✅ **Automatic deduplication** - No repeated work
- ✅ **Self-discovering** - Crawlers find new sites recursively
- ✅ **Continuous operation** - Runs indefinitely until stopped
- ✅ **Horizontally scalable** - Add more workers easily
- ✅ **Resilient** - Workers can restart without losing work

## 📋 Pipeline Stages

| Stage | Workers | Description |
|-------|---------|-------------|
| **Crawler** | 3 | Discover links on .onion pages |
| **Scraper** | 5 | Fetch page content via Tor |
| **Parser** | 3 | Extract structured data (posts, threads) |
| **Translator** | 2 | Translate to English (LibreTranslate) |
| **Extractor** | 2 | Extract intelligence (contacts, services) |
| **Analyzer** | 1 | Generate insights with LLM (Ollama) |

## 📊 Output

## 📊 Output

Data flows through these directories:

- `data/raw/*.json` - Raw HTML from scraped pages
- `data/parsed/*.json` - Structured forum data (threads, posts)
- `data/translated/*.json` - Translated posts (→ English)
- `data/extracted/*.json` - Extracted intelligence (contacts, services, IOCs)
- `data/analyzed/*.json` - LLM-generated insights and analysis

## 🔍 Monitoring

### Real-time Dashboard
```bash
./monitor-queues.sh
```

### Check Queue Status
```bash
redis-cli LLEN queue:urls_to_crawl
redis-cli LLEN queue:urls_to_scrape
redis-cli SCARD set:processed_urls
```

### View Worker Logs
```bash
docker-compose logs -f crawler
docker-compose logs -f scraper
docker-compose logs -f extractor
```

## ⚙️ Configuration

### Scale Workers
Edit `docker-compose.yml` or use:
```bash
docker-compose up -d --scale scraper=10
docker-compose up -d --scale crawler=5
```

### Environment Variables
Set in `docker-compose.yml` or `.env`:
- `REDIS_URL` - Redis connection (default: redis://redis:6379)
- `TOR_SOCKS_HOST` - Tor proxy host (default: tor)
- `TRANSLATOR_API_URL` - LibreTranslate endpoint
- `OLLAMA_MODEL` - LLM model to use (default: phi3:mini)

## 🛠️ Management Commands

```bash
# Stop all workers
docker-compose down

# Reset everything (clear queues)
docker-compose down -v
redis-cli FLUSHALL

# Add URLs manually
redis-cli RPUSH queue:urls_to_crawl '{"url":"http://example.onion","depth":0}'

# View queue contents
redis-cli LRANGE queue:urls_to_scrape 0 10
```

## 📚 Documentation

- [QUEUE-QUICKSTART.md](QUEUE-QUICKSTART.md) - Detailed getting started guide
- [QUEUE-ARCHITECTURE.md](QUEUE-ARCHITECTURE.md) - Architecture deep dive
- [MIGRATION-COMPLETE.md](MIGRATION-COMPLETE.md) - Migration summary

## 🔒 Security

- All scraping goes through Tor network
- Containers run with `read_only` and `no-new-privileges`
- Network isolation between zones
- No outbound connections except Tor and translation API

## Translation

The pipeline uses a self-hosted LibreTranslate instance (free, no API key needed).

```bash
# First run: start LibreTranslate (downloads language models)
docker compose up -d libretranslate

# Translate parsed content
docker compose run --rm translator
```
