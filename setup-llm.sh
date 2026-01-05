#!/bin/bash
# Setup script for LLM Analyzer

set -e

echo "=== LLM Analyzer Setup ==="
echo ""

# Start Ollama service
echo "🚀 Starting Ollama service..."
sudo docker compose up -d ollama

echo "⏳ Waiting for Ollama to be ready..."
sleep 10

# Pull the model
echo "📥 Pulling phi3:mini model (this may take a few minutes)..."
sudo docker compose exec ollama ollama pull phi3:mini

echo ""
echo "✅ Setup complete!"
echo ""
echo "The phi3:mini model is now available for analysis."
echo "You can now run the full pipeline with: ./run-pipeline.sh"
echo ""
echo "Optional: To use a different model, set OLLAMA_MODEL environment variable:"
echo "  export OLLAMA_MODEL=llama3.2:3b"
echo ""
echo "Available small models for 8GB RAM:"
echo "  - phi3:mini (recommended, 3.8B parameters, ~2.3GB)"
echo "  - llama3.2:3b (3B parameters, ~2GB)"
echo "  - gemma2:2b (2B parameters, ~1.6GB)"
echo ""

# Stop Ollama service
echo "🛑 Stopping Ollama service (will auto-start with pipeline)..."
sudo docker compose stop ollama

echo "Done!"
