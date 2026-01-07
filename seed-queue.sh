#!/bin/bash
# Seed script: Load initial URLs into the queue from targets.txt

TARGETS_FILE="${TARGETS_FILE:-targets.txt}"
REDIS_CONTAINER="${REDIS_CONTAINER:-cti-redis}"

echo "=== Queue Seeder ==="
echo "Redis container: $REDIS_CONTAINER"
echo "Targets file: $TARGETS_FILE"

# Check if Redis container is running
if ! sudo docker ps | grep -q "$REDIS_CONTAINER"; then
    echo "Error: Redis container '$REDIS_CONTAINER' is not running"
    echo "Start it with: sudo docker compose up -d redis"
    exit 1
fi

if [ ! -f "$TARGETS_FILE" ]; then
    echo "Error: $TARGETS_FILE not found"
    exit 1
fi

# Count URLs
url_count=$(grep -v '^#' "$TARGETS_FILE" | grep -v '^$' | wc -l)
echo "Found $url_count URLs to seed"

# Read each URL and push to crawl queue
added=0
while IFS= read -r url; do
    # Skip comments and empty lines
    [[ "$url" =~ ^#.*$ ]] && continue
    [[ -z "$url" ]] && continue
    
    # Push to crawl queue using docker exec
    # Format: {"url": "...", "depth": 0}
    json_data="{\"url\":\"$url\",\"depth\":0}"
    
    # Check if already in processed set
    if sudo docker exec "$REDIS_CONTAINER" redis-cli SISMEMBER "set:crawled_urls" "$url" | grep -q "0"; then
        sudo docker exec "$REDIS_CONTAINER" redis-cli RPUSH "queue:urls_to_crawl" "$json_data" > /dev/null
        ((added++))
        echo "  ✓ Added: $url"
    else
        echo "  - Skipped (already crawled): $url"
    fi
done < "$TARGETS_FILE"

echo ""
echo "✓ Seeded $added new URLs into queue:urls_to_crawl"

# Show queue stats
echo ""
echo "=== Queue Statistics ==="
sudo docker exec "$REDIS_CONTAINER" redis-cli LLEN "queue:urls_to_crawl" | xargs echo "URLs to crawl:"
sudo docker exec "$REDIS_CONTAINER" redis-cli LLEN "queue:urls_to_scrape" | xargs echo "URLs to scrape:"
sudo docker exec "$REDIS_CONTAINER" redis-cli LLEN "queue:files_to_parse" | xargs echo "Files to parse:"
sudo docker exec "$REDIS_CONTAINER" redis-cli SCARD "set:crawled_urls" | xargs echo "Crawled URLs:"
sudo docker exec "$REDIS_CONTAINER" redis-cli SCARD "set:processed_urls" | xargs echo "Processed URLs:"
