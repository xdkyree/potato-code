#!/bin/bash
# Dark Web Intel Pipeline - Full Run
# Scrapes targets, parses HTML, and translates to English

set -e  # Exit on error

echo "=== Dark Web Intel Pipeline ==="
echo ""

# Check if targets.txt exists and has content
if [ ! -f targets.txt ] || [ ! -s targets.txt ]; then
    echo "❌ Error: targets.txt is empty or missing"
    echo "   Add .onion URLs to targets.txt first"
    exit 1
fi

echo "📋 Targets:"
cat targets.txt
echo ""

# 1. Scrape
echo "🕷️  Step 1/3: Scraping .onion sites via Tor..."
sudo docker compose run --rm scraper
echo ""

# 2. Parse
echo "🔍 Step 2/3: Parsing forum posts..."
sudo docker compose run --rm parser
echo ""

# 3. Translate
echo "🌐 Step 3/5: Translating to English..."
sudo docker compose run --rm translator
echo ""

# 4. Extract Intelligence & LLM Analysis (parallel)
echo "🔎 Step 4/5: Extracting intelligence & running LLM analysis (parallel)..."
echo "   Starting Ollama service..."
sudo docker compose up -d ollama

# Wait for Ollama to be ready and pull the model
echo "   Pulling LLM model (this may take a few minutes on first run)..."
sleep 5
sudo docker compose exec ollama ollama pull phi3:mini || echo "   Note: Model will be pulled automatically on first use"

# Run extractor and analyzer in parallel
sudo docker compose run --rm extractor &
EXTRACTOR_PID=$!

sudo docker compose run --rm llmanalyzer &
LLM_PID=$!

# Wait for both to complete
wait $EXTRACTOR_PID
EXTRACTOR_EXIT=$?

wait $LLM_PID
LLM_EXIT=$?

# Stop Ollama service
sudo docker compose stop ollama

if [ $EXTRACTOR_EXIT -ne 0 ]; then
    echo "❌ Extractor failed with exit code $EXTRACTOR_EXIT"
fi

if [ $LLM_EXIT -ne 0 ]; then
    echo "⚠️  LLM Analyzer failed with exit code $LLM_EXIT"
fi

echo ""

echo "✅ Pipeline complete!"
echo "   📁 Raw data: data/raw/"
echo "   📁 Parsed data: data/parsed/"
echo "   📁 Translated data: data/translated/"
echo "   📁 Extracted intel: data/extracted/"
echo "   📁 LLM analysis: data/analyzed/"
echo ""

# Optional: Discover new targets
read -p "🔍 Discover new targets from intel? (y/n) " -n 1 -r
echo
if [[ $REPLY =~ ^[Yy]$ ]]; then
    echo "🕸️  Discovering new .onion targets..."
    sudo docker compose run --rm crawler
    echo ""
    echo "📋 Updated targets:"
    cat targets.txt
fi
