# Target Crawler

Minimalistic service that discovers new .onion targets from extracted intelligence, creating a self-expanding feedback loop.

## How It Works

1. **Reads extracted intelligence** from `data/extracted/` to find mentions of new .onion URLs
2. **Scans raw HTML** from `data/raw/` for any .onion links
3. **Deduplicates** against existing `targets.txt`
4. **Appends new targets** to `targets.txt` for the next scraping cycle

## Data Flow

```
Scrape → Parse → Translate → Extract → Crawler → (adds to targets.txt) → Scrape...
```

## Discovery Sources

- **Extracted contacts**: .onion URLs in service provider and supporting post contacts
- **Raw HTML content**: Any .onion links found in scraped HTML

## Pattern Matching

- Full URLs: `http://[hash].onion/path`
- Domains only: `[hash].onion` → converted to `http://[hash].onion`
- Filters out duplicates already in targets.txt

## Usage

### Manual Run
```bash
sudo docker compose run --rm crawler
```

### As Part of Pipeline
The `run-pipeline.sh` script now prompts to discover new targets after extraction:
```bash
./run-pipeline.sh
# At the end: "Discover new targets from intel? (y/n)"
```

## Security

- **Network**: None (isolated container)
- **Volumes**: Read-only access to data/extracted and data/raw
- **Write access**: Only to targets.txt
- **User**: Non-root (crawler:1000)

## Example Output

```
=== Target Crawler ===
Discovering from extracted: extracted_20251215144005.json
  Found 0 .onion URLs in extracted data
Discovering from raw: raw_20251215142824.json
  Found 4 .onion URLs in raw HTML
✓ Added 3 new targets to targets.txt
✓ Discovery complete
✓ Total .onion URLs found: 4
✓ New targets added: 3
✓ Duplicates filtered: 1
```

## Type Classification

The crawler attempts to guess target types:
- **forum**: Contains `/forum`, `/thread` in path
- **marketplace**: Contains `/market`, `/shop` in path
- **service**: Contains `/service` in path
- **unknown**: Cannot determine from URL alone

## Integration

Add to your workflow:
```bash
# Full automated cycle
./run-pipeline.sh && ./run-pipeline.sh  # Second run uses newly discovered targets
```

## Limitations

- Only discovers .onion v3 addresses (56-char hashes)
- Cannot validate if URLs are still active
- No rate limiting (relies on scraper for that)
- Minimal filtering (all .onion URLs are candidates)
