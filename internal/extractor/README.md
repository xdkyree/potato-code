# Advanced Threat Intelligence Extraction

This module provides comprehensive threat intelligence extraction from dark web content using both **hard indicators (regex)** and **soft intelligence (LLM-based)**.

## Architecture

### 1. Hard Extractor (Regex-based)
Located in `internal/extractor/regex.go`

**Extracts:**
- **Crypto Wallets**: Bitcoin (P2PKH, P2SH, Bech32), Monero (XMR), Ethereum (ETH)
- **Emails**: Valid email addresses (with blacklist filtering)
- **Onion Links**: Both v2 (16 chars) and v3 (56 chars) addresses
- **Telegram Handles**: @username format (5-32 chars)
- **IP Addresses**: IPv4 with optional ports (filters private ranges)

**Usage:**
```go
hardIOCs := extractor.ExtractHardIndicators(text)
log.Printf("Found %d indicators", hardIOCs.Count())
```

### 2. Soft Extractor (LLM-based)
Located in `internal/extractor/llm.go`

**Model Agnostic Interface** supporting:
- **Ollama** (self-hosted, default)
- **Google Gemini** (API-based)
- **OpenRouter** (multi-provider API)

**Extracts Threat Intelligence:**
```go
type ThreatIntel struct {
    Category    string  // "DDoS", "Ransomware", "Leak", "Market", "Botnet"
    Actor       string  // Group name or username
    Intent      string  // "Selling", "Recruiting", "Attacking"
    Price       string  // Pricing information
    
    // DDoS/Botnet Specifics
    Target      string  // Domain, IP, or organization
    BotnetName  string  // e.g., "Mirai", "Qbot"
    Method      string  // "UDP Flood", "HTTP-GET", "SYN Flood"
    Port        string  // Targeted ports
    
    Confidence  int     // 1-10 confidence score
}
```

**Usage:**
```go
cfg := extractor.LoadLLMConfigFromEnv()
provider, _ := extractor.NewLLMProvider(cfg)
intel, _ := provider.Analyze(ctx, text)
```

### 3. Advanced Extractor (Combined)
Located in `internal/extractor/advanced_extractor.go`

Combines both hard and soft extraction with intelligent triggering:

**Triggers LLM Analysis When:**
- Hard indicators are found (IOCs detected)
- DDoS/Botnet keywords present: `ddos`, `booter`, `stresser`, `mirai`, `flood`, `layer7`, `botnet`, etc.

**Features:**
- HTML to Markdown conversion for better LLM processing
- Automatic threat level assessment
- Context-aware classification
- Batch processing support

**Usage:**
```go
advExtractor := extractor.NewAdvancedExtractor(llmProvider)
result, _ := advExtractor.ExtractFromHTML(ctx, html, url)
```

## Configuration

Add to `.env`:

```bash
# Choose backend: "ollama", "gemini", or "openrouter"
LLM_BACKEND=ollama

# Ollama (self-hosted)
OLLAMA_URL=http://ollama:11434
OLLAMA_MODEL=llama3.2:3b

# Gemini (Google AI)
GEMINI_API_KEY=your_api_key
GEMINI_MODEL=gemini-2.0-flash-exp

# OpenRouter (Multi-provider)
OPENROUTER_API_KEY=your_api_key
OPENROUTER_MODEL=meta-llama/llama-3.1-8b-instruct
```

## Testing

Run the comprehensive test:

```bash
# Test with Ollama (default, requires Ollama running)
go run test/test_advanced_extraction.go

# Test with Gemini
export LLM_BACKEND=gemini
export GEMINI_API_KEY=your_key
go run test/test_advanced_extraction.go

# Test with OpenRouter
export LLM_BACKEND=openrouter
export OPENROUTER_API_KEY=your_key
go run test/test_advanced_extraction.go
```

## Integration Example

### In Crawler Worker

```go
import "github.com/kyree/darkweb-intel-pipeline/internal/extractor"

// Initialize once
cfg := extractor.LoadLLMConfigFromEnv()
llmProvider, _ := extractor.NewLLMProvider(cfg)
advExtractor := extractor.NewAdvancedExtractor(llmProvider)

// For each crawled page
for url, html := range crawledPages {
    ctx := context.Background()
    
    // Extract intelligence
    intel, err := advExtractor.ExtractFromHTML(ctx, html, url)
    if err != nil {
        log.Printf("Extraction failed: %v", err)
        continue
    }
    
    // Store in ClickHouse
    if intel.HardIOCs != nil && intel.HardIOCs.Count() > 0 {
        saveToClickHouse(url, intel)
    }
    
    // Alert on high-threat
    if intel.ThreatIntel != nil && intel.ThreatIntel.Confidence >= 8 {
        sendAlert(intel)
    }
}
```

## Data Schema

### ClickHouse Storage

Recommended table structure:

```sql
CREATE TABLE threat_intelligence (
    url String,
    extracted_at DateTime,
    
    -- Hard IOCs
    crypto_wallets Array(Tuple(type String, address String)),
    emails Array(String),
    onion_links Array(String),
    telegram_handles Array(String),
    ip_addresses Array(String),
    
    -- Soft Intel
    threat_category String,
    threat_actor String,
    threat_intent String,
    threat_price String,
    threat_target String,
    botnet_name String,
    attack_method String,
    target_port String,
    confidence UInt8,
    
    -- Metadata
    threat_level Enum8('low' = 1, 'medium' = 2, 'high' = 3),
    classifications Array(String)
    
) ENGINE = MergeTree()
ORDER BY (extracted_at, url);
```

## Performance

- **Hard Extraction**: ~1-5ms per page
- **LLM Extraction** (Ollama 3B): ~500-2000ms per page
- **LLM Extraction** (Gemini Flash): ~300-800ms per page

**Optimization Tips:**
1. Use `QuickAnalysis()` for fast triage
2. Enable LLM only for high-value targets
3. Batch process during off-peak hours
4. Cache LLM results by content hash

## Prompting Strategy

The system uses a standardized prompt across all providers:

```
You are a Cyber Threat Intelligence Analyst specializing in dark web analysis.

Focus on:
- DDoS services and attacks (targets, methods, botnets, ports)
- Botnet activity and infrastructure
- Service advertisements (actors, pricing, intent)

Return ONLY valid JSON matching the ThreatIntel schema.
If a field is not found, use null or empty string.
```

**Temperature:** 0.1 (low for consistent extraction)  
**Max Tokens:** 512 (sufficient for structured output)

## Example Output

```json
{
  "extracted_at": "2026-02-05T14:30:00Z",
  "source_file": "test://sample-ddos-service.onion",
  "hard_iocs": {
    "crypto_wallets": [
      {"type": "BTC", "address": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa"},
      {"type": "XMR", "address": "42ey1afDFnn4886T7196doS9GPMzexD9..."}
    ],
    "emails": ["cyberwar@securemail.onion"],
    "telegram": ["@ddos_master_pro"],
    "onion_links": ["7fa6xlti5joarlmkuhjaifa47ukgcwz6tfndgax45ocyn4rixm632jid.onion"],
    "ip_addresses": ["185.220.101.50:25565"]
  },
  "threat_intel": {
    "category": "DDoS",
    "actor": "CyberWarrior_2024",
    "intent": "Selling",
    "price": "$50-600 USD",
    "target": "gaming-server.com",
    "botnet_name": "Mirai",
    "method": "HTTP-GET, SYN Flood, DNS Amplification",
    "port": "80, 443, 53",
    "confidence": 9
  },
  "threads": [{
    "threat_level": "high",
    "classification": ["ddos-service", "commercial-service"]
  }]
}
```

## Error Handling

The extractor is designed to be resilient:

1. **HTML Parsing Fails**: Falls back to raw text extraction
2. **LLM Unavailable**: Only hard extraction runs (degrades gracefully)
3. **Invalid JSON from LLM**: Logs warning, returns hard IOCs only
4. **Timeout**: 30-second default, configurable per-call

## Future Enhancements

- [ ] Support for Claude/Anthropic provider
- [ ] Custom regex patterns via config
- [ ] Machine learning-based IOC validation
- [ ] Multi-language support for LLM prompts
- [ ] Structured output validation with JSON schema
- [ ] IOC deduplication across documents
- [ ] Temporal analysis (track IOCs over time)
