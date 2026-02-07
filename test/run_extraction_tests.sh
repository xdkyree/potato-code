#!/bin/bash

# Test script for Advanced Threat Intelligence Extractor

set -e

echo "=== Building Test ==="
go build -o /tmp/test_extraction test/test_advanced_extraction.go

echo ""
echo "=== Running Tests ==="
echo ""

# Run without LLM (hard extraction only)
echo "--- Test 1: Hard Extraction Only (No LLM) ---"
LLM_BACKEND="" /tmp/test_extraction

echo ""
echo "--- Test 2: With Ollama (if available) ---"
LLM_BACKEND=ollama OLLAMA_URL=http://localhost:11434 /tmp/test_extraction || echo "Ollama not available - skipping"

echo ""
echo "=== All Tests Complete ==="
echo ""
echo "Output saved to: test/advanced_extraction_output.json"
cat test/advanced_extraction_output.json | jq -C '.' 2>/dev/null || cat test/advanced_extraction_output.json
