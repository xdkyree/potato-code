# Dark Web Intel Pipeline

Scrape .onion sites, parse forum posts, and translate to English.

## Quick Start

```bash
# Add URLs to scrape
echo "http://example.onion" > targets.txt

# Start services
docker compose up -d tor libretranslate

# Run the full pipeline
./run-pipeline.sh
```

## Manual Steps

```bash
# Scrape
docker compose run --rm scraper

# Parse
docker compose run --rm parser

# Translate
docker compose run --rm translator

# Extract intelligence
docker compose run --rm extractor
```

## Output

- `data/raw/*.json` - Raw HTML from scraped pages
- `data/parsed/*.json` - Extracted forum posts with structure
- `data/translated/*.json` - Translated posts (Russian → English)
- `data/extracted/*.json` - Extracted intelligence (contacts, pricing, indicators)

## Architecture

```
Scraper (Tor) → Parser → Translator → Extractor → data/extracted/
```

**Scraper**: Fetches pages via Tor  
**Parser**: Auto-detects forum type (XenForo, DDoS forums, etc.), extracts posts  
**Translator**: Translates content using self-hosted LibreTranslate  
**Extractor**: Extracts intelligence using regex (Telegram, emails, pricing, keywords)

## Translation

The pipeline uses a self-hosted LibreTranslate instance (free, no API key needed).

```bash
# First run: start LibreTranslate (downloads language models)
docker compose up -d libretranslate

# Translate parsed content
docker compose run --rm translator
```
