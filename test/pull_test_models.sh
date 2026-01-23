#!/bin/bash
set -e

echo "════════════════════════════════════════════════════════════════"
echo "    Pulling Models for Testing (Low-Spec Optimized)"
echo "════════════════════════════════════════════════════════════════"
echo
echo "Hardware constraints: 6GB RAM, no dedicated GPU"
echo "Models will be pulled sequentially to avoid memory issues"
echo

# Check if Ollama is running
if ! curl -s http://localhost:11434/api/tags > /dev/null 2>&1; then
    echo "❌ Ollama is not running. Please start it first:"
    echo "   sudo docker compose -f docker-compose.llm.yml up -d ollama"
    exit 1
fi

echo "✅ Ollama is ready"
echo

# Models optimized for low-spec hardware (sorted by size)
# Sequential testing allows larger models since previous ones are unloaded
MODELS=(
    "qwen2.5:0.5b"      # Already have
    "llama3.2:1b"       # ~1GB - Meta's efficient
    "qwen2.5:1.5b"      # ~1.5GB - Better Qwen
    "gemma2:2b"         # ~2GB - Google's structured extraction
    # phi3:mini already pulled
    "phi3.5:latest"     # ~3.8GB - Newer Phi
    "qwen2.5:3b"        # ~3GB - Best Qwen for this hardware
    "llama3.2:3b"       # ~3GB - Better Llama
)

echo "📋 Models to pull:"
for model in "${MODELS[@]}"; do
    echo "  - $model"
done
echo

# Check which models are already available
echo "Checking existing models..."
EXISTING=$(curl -s http://localhost:11434/api/tags | jq -r '.models[].name')
echo "Already available:"
echo "$EXISTING" | sed 's/^/  ✓ /'
echo

# Pull missing models
for model in "${MODELS[@]}"; do
    if echo "$EXISTING" | grep -q "^${model}$"; then
        echo "⏭️  Skipping $model (already exists)"
    else
        echo "📥 Pulling $model..."
        sudo docker compose -f /home/maciej/darkweb-intel-pipeline/docker-compose.llm.yml exec -T ollama ollama pull "$model"
        echo "✅ $model pulled successfully"
        echo
    fi
done

echo "════════════════════════════════════════════════════════════════"
echo "✅ All models ready for testing!"
echo
echo "Available models:"
curl -s http://localhost:11434/api/tags | jq -r '.models[] | "  • \(.name) - \(.size / 1024 / 1024 / 1024 | floor)GB - \(.details.parameter_size)"'
echo
echo "Run comparison with: ./test/compare_models.sh"
echo "════════════════════════════════════════════════════════════════"
