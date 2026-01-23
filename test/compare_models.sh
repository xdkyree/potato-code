#!/bin/bash
set -e

echo "════════════════════════════════════════════════════════════════"
echo "         LLM Model Comparison - Scientific Evaluation"
echo "════════════════════════════════════════════════════════════════"
echo

# Check if Ollama is running
if ! curl -s http://localhost:11434/api/tags > /dev/null 2>&1; then
    echo "❌ Ollama is not running. Please start it first:"
    echo "   docker compose -f docker-compose.llm.yml up -d ollama"
    exit 1
fi

echo "✅ Ollama is ready"
echo

# List available models
echo "📋 Available models:"
curl -s http://localhost:11434/api/tags | jq -r '.models[].name' | sed 's/^/  - /'
echo

# Ask which models to test
echo "💡 Edit test_model_comparison.go to add/remove models from the test list"
echo "   Default models: qwen2.5:0.5b, phi3:mini"
echo

read -p "Press Enter to start testing (or Ctrl+C to cancel)..."

# Set environment
cd /home/maciej/darkweb-intel-pipeline
export OLLAMA_URL=http://localhost:11434

# Run comparison
echo
echo "🚀 Starting model comparison..."
echo

go run test_model_comparison.go

echo
echo "✅ Comparison complete!"
echo
