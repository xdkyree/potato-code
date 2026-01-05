# LLM Analyzer

The LLM Analyzer enhances threat intelligence extraction by using a local language model to analyze context, intent, and subtle indicators that cannot be detected through regex patterns.

## Features

The LLM analyzer enriches each thread with:

- **Intent Analysis**: Understanding the true purpose behind posts (scam, legitimate service, etc.)
- **Trust Indicators**: Elements suggesting credibility (reviews, reputation, consistency)
- **Red Flags**: Warning signs, inconsistencies, or suspicious patterns
- **Communication Style**: Analysis of how the threat actor communicates
- **Implied Capabilities**: Technical resources and skills the actor claims or implies
- **Network Indicators**: Infrastructure, networks, or technical details mentioned
- **TTPs Identified**: Tactics, Techniques, and Procedures used
- **Confidence Score**: AI's confidence in the analysis (0.0-1.0)
- **Recommended Actions**: Security team actions based on the intelligence

## Architecture

- **Ollama**: Local LLM inference engine
- **Model**: phi3:mini (default) - 3.8B parameters, ~2.3GB RAM
- **Docker**: Containerized deployment
- **Parallel Execution**: Runs alongside regex-based extractor

## Setup

### Initial Setup

Run the setup script once to download the LLM model:

```bash
./setup-llm.sh
```

This will:
1. Start Ollama service
2. Download the phi3:mini model (~2.3GB)
3. Stop the service (ready for pipeline execution)

### Model Options

For 8GB total RAM, these models work well:

| Model | Parameters | RAM Usage | Best For |
|-------|-----------|-----------|----------|
| phi3:mini | 3.8B | ~2.3GB | Balanced (recommended) |
| llama3.2:3b | 3B | ~2GB | Efficient |
| gemma2:2b | 2B | ~1.6GB | Most lightweight |

To use a different model:

```bash
export OLLAMA_MODEL=llama3.2:3b
./run-pipeline.sh
```

## Usage

The LLM analyzer runs automatically as part of the pipeline:

```bash
./run-pipeline.sh
```

It executes in parallel with the regex-based extractor during step 4.

### Output

Results are saved to `data/analyzed/analyzed_YYYYMMDDHHMMSS.json`:

```json
{
  "analyzed_at": "2026-01-05T13:30:00Z",
  "source_file": "extracted_20260105130623.json",
  "threads": [
    {
      "thread_title": "...",
      "service_provider": {...},
      "llm_analysis": {
        "intent_analysis": "This appears to be a DDoS-for-hire service...",
        "trust_indicators": [
          "Positive reviews from multiple users",
          "Consistent pricing structure"
        ],
        "red_flags": [
          "Unusually low prices for long-term attacks",
          "Telegram as only contact method"
        ],
        "communication_style": "Professional but cautious",
        "implied_capabilities": [
          "Layer 7 DDoS attacks",
          "Cloudflare bypass capabilities"
        ],
        "network_indicators": [
          "Claims access to botnet infrastructure"
        ],
        "ttps_identified": [
          "DDoS-as-a-Service business model",
          "Anonymous messaging for OPSEC"
        ],
        "confidence_score": 0.85,
        "recommended_actions": [
          "Monitor Telegram contact for IOCs",
          "Track pricing trends for market analysis",
          "Correlate with known DDoS campaigns"
        ]
      }
    }
  ]
}
```

## Performance

- **Processing Time**: ~30-60 seconds per thread (depending on model)
- **RAM Usage**: 2-3GB (leaves ~5GB for other services)
- **Parallelization**: Runs alongside extractor to save time

## Troubleshooting

### Ollama Connection Issues

If the analyzer can't connect to Ollama:

```bash
# Check Ollama status
sudo docker compose ps ollama

# View Ollama logs
sudo docker compose logs ollama

# Restart Ollama
sudo docker compose restart ollama
```

### Out of Memory

If you get OOM errors, try a smaller model:

```bash
export OLLAMA_MODEL=gemma2:2b
./run-pipeline.sh
```

### Model Download Fails

Manually pull the model:

```bash
sudo docker compose up -d ollama
sudo docker compose exec ollama ollama pull phi3:mini
```

## Environment Variables

- `OLLAMA_URL`: Ollama API endpoint (default: `http://ollama:11434`)
- `OLLAMA_MODEL`: Model to use (default: `phi3:mini`)

## Technical Details

### API Communication

The analyzer uses Ollama's REST API:

```
POST http://ollama:11434/api/generate
{
  "model": "phi3:mini",
  "prompt": "...",
  "stream": false,
  "format": "json"
}
```

### Prompt Engineering

The analyzer uses structured prompts that:
1. Provide full thread context as JSON
2. Request specific analysis categories
3. Enforce JSON output format for parsing
4. Guide the model toward security-focused insights

## Future Enhancements

- [ ] Batch processing for multiple threads
- [ ] Custom fine-tuned models for dark web content
- [ ] Integration with threat intelligence feeds
- [ ] Automated correlation with known threat actors
- [ ] Real-time alerting for high-threat indicators
