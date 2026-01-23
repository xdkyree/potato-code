#!/bin/bash
set -e

echo "=== Running LLM Parser Tests ==="
echo

# Check if Ollama is running
if ! curl -s http://localhost:11434/api/tags > /dev/null 2>&1; then
    echo "❌ Ollama is not running. Please start it first:"
    echo "   docker compose -f docker-compose.llm.yml up -d ollama"
    exit 1
fi

# Check if model is available
MODEL="${OLLAMA_MODEL:-qwen2.5:1.5b}"
if ! curl -s http://localhost:11434/api/tags | grep -q "$MODEL"; then
    echo "📥 Pulling model $MODEL..."
    docker compose -f docker-compose.llm.yml exec -T ollama ollama pull "$MODEL"
fi

echo "✅ Ollama is ready"
echo "📋 Running test suite..."
echo

# Build and run tests
cd /home/maciej/darkweb-intel-pipeline
export OLLAMA_URL=http://localhost:11434
export OLLAMA_MODEL=$MODEL

go run test_llm_parser.go
