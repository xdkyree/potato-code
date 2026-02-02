#!/bin/bash

# Test LLM Parser with Different Models
# This script tests the batch findings extraction with various model sizes

set -e

CLICKHOUSE_DSN="http://maciej:uXWCeVqa8w26009221112@rhodos.ewi.tudelft.nl:8123?database=maciej"
OLLAMA_URL="http://localhost:11434"

echo "=========================================="
echo "LLM Parser Multi-Chunk Extraction Test"
echo "=========================================="
echo ""

# Check if larger models are available
echo "Checking available Ollama models..."
AVAILABLE_MODELS=$(ollama list | awk 'NR>1 {print $1}')
echo "Available models:"
echo "$AVAILABLE_MODELS"
echo ""

# Test with each available model
for MODEL in qwen3:4b qwen2.5:3b qwen2.5:7b llama3.2:3b; do
    if echo "$AVAILABLE_MODELS" | grep -q "^${MODEL}"; then
        echo "=========================================="
        echo "Testing with model: $MODEL"
        echo "=========================================="
        
        CLICKHOUSE_DSN="$CLICKHOUSE_DSN" \
        OLLAMA_URL="$OLLAMA_URL" \
        OLLAMA_MODEL="$MODEL" \
        go run test/test_batch_findings.go 2>&1 | tee "test/batch_test_${MODEL//:/}_v9.txt"
        
        echo ""
        echo "Results summary for $MODEL:"
        tail -20 "test/batch_test_${MODEL//:/}_v9.txt" | grep -E "(Extracted|Finding|PASSED|FAILED)"
        echo ""
    else
        echo "⚠️  Model $MODEL not available. To install:"
        echo "   ollama pull $MODEL"
        echo ""
    fi
done

echo "=========================================="
echo "Test Complete"
echo "=========================================="
echo ""
echo "Output files:"
ls -lh test/batch_test_*_v9.txt 2>/dev/null || echo "No test output files found"
echo ""
echo "To install recommended model:"
echo "  ollama pull qwen2.5:3b"
