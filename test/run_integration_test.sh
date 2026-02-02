#!/bin/bash
#
# Pipeline Integration Test Runner
# Runs comprehensive integration test for the darkweb-intel-pipeline
#

set -e  # Exit on error

echo "=== Pipeline Integration Test Runner ==="
echo ""

# Check if running in Docker environment
if [ -f /.dockerenv ]; then
    echo "Running inside Docker container"
    USE_DOCKER_HOSTS=true
else
    echo "Running on host machine"
    USE_DOCKER_HOSTS=false
fi

# Set default environment variables
if [ "$USE_DOCKER_HOSTS" = true ]; then
    export CLICKHOUSE_DSN="${CLICKHOUSE_DSN:-clickhouse://default:@clickhouse:9000/default}"
    export REDIS_URL="${REDIS_URL:-redis://redis:6379}"
    export OLLAMA_URL="${OLLAMA_URL:-http://ollama:11434}"
else
    # Use remote ClickHouse as configured in docker-compose.yml
    export CLICKHOUSE_DSN="${CLICKHOUSE_DSN:-http://maciej:uXWCeVqa8w26009221112@rhodos.ewi.tudelft.nl:8123?database=maciej}"
    export REDIS_URL="${REDIS_URL:-redis://localhost:6379}"
    export OLLAMA_URL="${OLLAMA_URL:-http://localhost:11434}"
fi

export OLLAMA_MODEL="${OLLAMA_MODEL:-qwen3:1.7b}"

echo "Environment:"
echo "  CLICKHOUSE_DSN: $CLICKHOUSE_DSN"
echo "  REDIS_URL: $REDIS_URL"
echo "  OLLAMA_URL: $OLLAMA_URL"
echo "  OLLAMA_MODEL: $OLLAMA_MODEL"
echo ""

# Check if services are reachable
echo "Checking services..."

# Check Redis
if command -v redis-cli &> /dev/null && [ "$USE_DOCKER_HOSTS" = false ]; then
    if redis-cli -u "$REDIS_URL" ping &> /dev/null; then
        echo "  ✓ Redis is reachable"
    else
        echo "  ✗ Redis is not reachable"
        echo "    Start with: sudo docker compose up -d redis"
        exit 1
    fi
else
    echo "  ⚠ Skipping Redis check (not available or in Docker)"
fi

# Check if LLM model is available (only if we can access docker)
if command -v docker &> /dev/null && [ "$USE_DOCKER_HOSTS" = false ]; then
    if sudo docker compose ps 2>/dev/null | grep -q "ollama"; then
        echo "  ✓ Ollama container is running"
        
        # Check if model exists
        if sudo docker compose exec -T ollama ollama list 2>&1 | grep -q "$OLLAMA_MODEL"; then
            echo "  ✓ Model $OLLAMA_MODEL is available"
        else
            echo "  ⚠ Model $OLLAMA_MODEL not found, but continuing anyway..."
        fi
    else
        echo "  ⚠ Ollama container status unclear, continuing anyway..."
    fi
else
    echo "  ⚠ Skipping Ollama check (Docker not available or in container)"
fi

echo ""
echo "Starting integration test..."
echo "================================"
echo ""

# Run the test
cd "$(dirname "$0")/.."
go run test/test_integration_pipeline.go

exit_code=$?

echo ""
echo "================================"
if [ $exit_code -eq 0 ]; then
    echo "✅ Integration test completed successfully"
else
    echo "❌ Integration test failed with exit code: $exit_code"
fi

exit $exit_code
