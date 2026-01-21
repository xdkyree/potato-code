#!/bin/bash
# Add a single URL to the crawl queue

REDIS_CONTAINER="${REDIS_CONTAINER:-cti-redis}"

# Check if URL argument is provided
if [ -z "$1" ]; then
    echo "Usage: $0 <url>"
    echo "Example: $0 http://exampleonion.onion/forum"
    exit 1
fi

URL="$1"

echo "=== Add URL to Queue ==="
echo "Redis container: $REDIS_CONTAINER"
echo "URL: $URL"

# Check if Redis container is running
if ! sudo docker ps | grep -q "$REDIS_CONTAINER"; then
    echo "Error: Redis container '$REDIS_CONTAINER' is not running"
    echo "Start it with: sudo docker compose up -d redis"
    exit 1
fi

# Format: {"url": "...", "depth": 0}
json_data="{\"url\":\"$URL\",\"depth\":0}"

# Check if already in processed set
if sudo docker exec "$REDIS_CONTAINER" redis-cli SISMEMBER "set:crawled_urls" "$URL" | grep -q "0"; then
    sudo docker exec "$REDIS_CONTAINER" redis-cli RPUSH "queue:urls_to_crawl" "$json_data" > /dev/null
    echo "✓ Added URL to queue:urls_to_crawl"
else
    echo "⚠ URL already crawled. Adding anyway..."
    sudo docker exec "$REDIS_CONTAINER" redis-cli RPUSH "queue:urls_to_crawl" "$json_data" > /dev/null
    echo "✓ Added URL to queue:urls_to_crawl"
fi

# Show queue status
queue_length=$(sudo docker exec "$REDIS_CONTAINER" redis-cli LLEN "queue:urls_to_crawl")
echo ""
echo "Current queue length: $queue_length URLs"
