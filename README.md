# Dark Web Intelligence Pipeline

A fully automated, scalable dark web threat intelligence collection system written in Go. The pipeline continuously discovers, crawls, and analyses `.onion` sites, extracting hard indicators of compromise (IOCs) via regex and structured threat intelligence via a local LLM, and stores results in ClickHouse for analysis.

> **Last fully audited:** 2026-02-23. See [Design Notes & Known Issues](#design-notes--known-issues) for all open issues and inconsistencies found during the audit.

---

## Table of Contents

- [Overview](#overview)
- [Architecture](#architecture)
- [Data Flow](#data-flow)
- [Services](#services)
  - [Seeder](#seeder)
  - [Crawler](#crawler)
  - [Extractor](#extractor)
  - [LLM Parser](#llm-parser)
  - [Supporting Infrastructure](#supporting-infrastructure)
- [Queue System (Redis)](#queue-system-redis)
- [Filter Pipeline](#filter-pipeline)
- [Threat Scoring (Sentry)](#threat-scoring-sentry)
- [LLM Analysis Pipeline](#llm-analysis-pipeline)
- [ClickHouse Schema](#clickhouse-schema)
- [Configuration Reference](#configuration-reference)
- [Data Files](#data-files)
- [Utility Scripts](#utility-scripts)
- [Quick Start](#quick-start)
- [Scaling](#scaling)
- [Design Notes & Known Issues](#design-notes--known-issues)

---

## Overview

The pipeline is a chain of four independent Go microservices communicating exclusively through Redis queues. All HTTP traffic is proxied through Tor. ClickHouse is used as the storage backend. Ollama (self-hosted LLM inference) runs externally to the Docker Compose stack and is accessed via `host.docker.internal`.

**What it collects:**
- Markdown (converted from HTML) from `.onion` pages — stored in the `raw` ClickHouse table
- Hard IOCs via regex: Bitcoin (P2PKH/P2SH/Bech32), Monero, and Ethereum wallets; email addresses; onion links (v2+v3); Telegram handles; public IPv4 addresses — stored in `hard_iocs`
- Structured threat intel: threat category, actor, intent, price, target, botnet/method names, confidence score, summary — stored in `llm_extracted`

**What it filters out:**
- Pages with no relevant keywords (Aho-Corasick allow-list gate)
- Pages matching hazardous content terms (regex word-boundary block-list gate)
- Near-duplicate pages (SimHash, Hamming distance ≤ 3, 7-day TTL window)
- Content scoring below the threat density threshold of 50 points (never sent to LLM)
- LLM quick-classify gate: pages the model labels `DIRECTORY`, `LOGIN`, or `OTHER`

---

## Architecture

\`\`\`
┌─────────────────────────────────────────────────────────────────────┐
│  External                                                           │
│    Ollama ──────────────────────────────────────────┐              │
│    ClickHouse (remote) ─────────────────────────────┼──┐           │
└─────────────────────────────────────────────────────┼──┼───────────┘
                                                       │  │
     ┌─────────────────────────────────────────────────┼──┼──────┐
     │  Docker Compose Stack                           │  │      │
     │                                                 │  │      │
     │  ┌──────────┐   Redis queues   ┌───────────┐   │  │      │
     │  │  Seeder  │ ───────────────► │  Crawler  │   │  │      │
     │  └──────────┘                  └─────┬─────┘   │  │      │
     │       │ Tor                          │ Tor      │  │      │
     │       ▼                              ▼          │  │      │
     │  Dark Web Search         Markdown → ClickHouse ─►  │      │
     │  Engines (.onion)        .onion links → back to queue     │
     │                                      │               │    │
     │                                      ▼               │    │
     │                               ┌──────────────┐       │    │
     │                               │  Extractor   │       │    │
     │                               └──────┬───────┘       │    │
     │                                      │ IOCs → ClickHouse ─►
     │                                      │ (if score ≥ 50)    │
     │                                      ▼                    │
     │                          ┌───────────────────┐           │
     │                          │   LLM Parser      │           │
     │                          └──────────┬────────┘           │
     │                                     │ Intel → ClickHouse ►
     │                                     │                    │
     │  Redis ◄────────────────────────────┘                    │
     │  (queues, dedup sets, simhash sets)                      │
     └──────────────────────────────────────────────────────────┘
\`\`\`

---

## Data Flow

\`\`\`
1. SEED
   Reads all members of seeder:keywords Redis set (SMembers).
   ⚠ If the set is empty → logs "No keywords found", exits cycle silently,
     seeder:ready is NEVER set → crawler hangs forever. Pre-populate first (see Quick Start).
   For each keyword, queries every engine in data/seeder-engines.txt via Tor.
   URL extraction: https?://[a-z2-7]{56}\.onion  (v3 only — v2 addresses silently dropped)
   Per-URL recrawl gate: seeder:last_crawled hash (24 h TTL).
   New or stale URLs → queue:urls_to_crawl as CrawlJob{URL, Depth:0}.
   After cycle completes → seeder:ready = "1" (no TTL).

2. CRAWL
   Blocks on queue:urls_to_crawl (BLPop, 5 s timeout).
   URL dedup: SADD set:crawled_urls → skip if already seen.
   Fetch via Tor SOCKS5; TLS verification disabled; redirects NOT auto-followed.
   Access-queue bypass: if body contains DDoS-protection keywords →
     launch headless Chromium (chromedp) proxied through Tor, obtain cookies, retry.
   Link extraction: regex [a-z2-7]{16,56}\.onion; resolve relative hrefs;
     filter .css/.js/.png/.woff etc. → push new links to queue:urls_to_crawl
     as CrawlJob{URL, Depth: parent+1}. MaxDepth = 999 (effectively unlimited).
   Content dedup: SimHash(markdown) → SADD set:crawled_content_hash → skip if duplicate.
   HTML → Markdown (html-to-markdown library). html_body ALWAYS written as "".
   Batch insert to ClickHouse raw (≤10 rows / 30 s flush):
     { url, scraped_at, http_status, html_body="", markdown_body, content_hash }
   If markdown_body != "" → PushUnique(queue:files_to_extract, set:extract_queued, url).

3. EXTRACT
   Blocks on queue:files_to_extract (BLPop).
   Reads markdown_body from ClickHouse raw table.
   ExtractHardIndicators (regex):
     BTC (P2PKH/P2SH/Bech32), XMR (95/106-char), ETH (0x+40 hex),
     Emails (false-positive domain blacklist), Onion links (v2+v3),
     Telegram (@username 5–32 chars), Public IPv4 (RFC1918 filtered).
   ShouldAnalyze (Sentry scoring) → AnalysisDecision with per-category breakdown.
   Batch insert to ClickHouse hard_iocs (≤10 rows / 30 s flush).
   If total_score ≥ 50 AND url ∉ set:llm_queued:
     → SADD set:llm_queued; ZADD queue:raw_to_llm score=total_score member=url.

4. LLM PARSE
   Blocks on queue:raw_to_llm (BZPopMax — highest score first).
   Skip if url ∈ set:llm_processed.
   WaitForOllama: polls /api/tags every 30 s until Ollama is healthy.
   Reads markdown_body from ClickHouse raw.
   Filter pipeline (internal/filter):
     Stage 1: Aho-Corasick keyword allow-list (critical-keywords.txt + filter:dynamic_keywords)
     Stage 2: Hazmat regex block-list (hazmat_terms.txt, \b word-boundary)
     Stage 3: SimHash near-dup (Hamming ≤ 3, simhash:hashes sorted set, 7-day TTL)
   LLM analysis (internal/llmparser):
     Gate 1: strings.Contains keyword scan (0 tokens, instant)
     Gate 2: Ollama quick-classify → ONE WORD: THREAT/MARKET/DIRECTORY/LOGIN/OTHER
             (~1500 tokens); THREAT and MARKET pass; errors FAIL OPEN → Gate 3.
     Gate 3: Smart-chunked full extraction → ThreatIntel JSON per chunk (~5000 tokens/chunk)
   Smart chunking: IOC/keyword offsets → 2000-char windows → cluster (≤800 char gap)
     → merge to ≤5000-char chunks, newline-snapped. Fallback: first 4000 chars.
   Insert LLMExtracted records to ClickHouse llm_extracted.
   SADD set:llm_processed url.
\`\`\`

---

## Services

### Seeder

**Entry point:** `cmd/seeder/main.go`  
**Package:** `internal/seeder/`  
**Dockerfile:** `Dockerfile.seeder`

Periodically queries dark web search engines for keywords drawn from the `seeder:keywords` Redis set, feeding the crawl queue with new `.onion` URLs.

**Startup:** Creates a `seeder.Monitor` using `queue.NewClient`; state operations share the same underlying `*redis.Client` via `GetRedisClient()`. Loads engine templates from `SEEDER_ENGINES_FILE`. Calls `runCycle()` immediately, then repeats on `SEEDER_INTERVAL` (default `1h`).

**Each `runCycle()`:**
1. `SMembers seeder:keywords` — if empty, logs `"No keywords found in seeder:keywords"` and returns immediately. **`seeder:ready` is NOT set**, so the crawler will wait indefinitely. This is the most critical operational prerequisite (see [Known Issues](#design-notes--known-issues) #1).
2. For each keyword, calls `Searcher.Search` across all engine templates (`{query}` = `url.QueryEscape(keyword)`, per-request Tor timeout 30 s).
3. URL regex: `https?://[a-z2-7]{16,56}\.onion` — matches both v2 (16-char) and v3 (56-char) addresses.
4. Each discovered URL checked against `seeder:last_crawled` hash; pushed to `queue:urls_to_crawl` as `CrawlJob{URL, Depth:0}` if not seen within 24 hours.
5. Sets `seeder:ready = "1"` (no TTL) after the full keyword loop completes.

> **The `seeder:keywords` set is never written by the Seeder itself.** Without it the pipeline produces zero output and no prominent error is raised.

### Crawler

**Entry point:** `cmd/crawler/main.go`  
**Package:** `internal/crawler/`  
**Dockerfile:** `Dockerfile.crawler`

Fetches `.onion` pages over Tor, extracts links, converts HTML to Markdown, and stores content in ClickHouse.

**Startup sequence:**
1. Connects to Redis with up to 10 retries (exponential backoff from 2 s).
2. If `WAIT_FOR_SEEDER=true` (default), polls `seeder:ready` every 5 s until `"1"`.
3. Creates Tor SOCKS5 HTTP client: TLS verification skipped, redirects **not** auto-followed, User-Agent spoofed as Firefox.
4. Connects to ClickHouse, calls `EnsureTable` on the `raw` table.

**Per-job processing (`CrawlJob{URL, Depth}`):**
1. **URL dedup:** `SADD set:crawled_urls` — skip if already seen.
2. **Fetch:** `GET` via Tor; network errors → retry queue (exponential, max 5 attempts).
3. **Access-queue bypass:** Scans body for keywords like `"access queue"`, `"ddos-guard"`, `"please wait"`. If matched → launches headless Chromium (`chromedp`, also proxied via Tor), renders page, obtains bypass cookies, retries the plain HTTP request with those cookies.
4. **Link extraction:** Regex `[a-z2-7]{16,56}\.onion` (v2 + v3). Relative hrefs resolved against base URL. Filters `.css`, `.js`, `.png`, `.jpg`, `.gif`, `.svg`, `.woff`, `.woff2`, `.ttf`, `.ico`. Each new link pushed as `CrawlJob{URL, Depth: current+1}`. `MaxDepth=999` is effectively unlimited; `SameDomainOnly=false`.
5. **Content dedup:** `GenerateSimHash(markdown)` → `"simhash:<16-hex>"`. `SADD set:crawled_content_hash` — skip writing if duplicate.
6. **Conversion:** HTML → Markdown via `html-to-markdown` library (`internal/extractor/htmlconvert.go`).
7. **ClickHouse write (batched):** `raw` table with `html_body=""`. Batch size 10; 30 s ticker flushes partial batches.
8. **Queue:** If `markdown_body != ""` → `PushUnique(queue:files_to_extract, set:extract_queued, url)`.

> **`html_body` is always `""`**. The column exists in the schema for forward compatibility but is never populated. All content is stored as Markdown only.

### Extractor

**Entry point:** `cmd/extractor/main.go`  
**Package:** `internal/extractor/`, `internal/intelligence/`  
**Dockerfile:** `Dockerfile.extractor`

Pulls Markdown from ClickHouse, runs regex IOC extraction and threat scoring, and enqueues high-scoring pages for LLM analysis.

**At startup** reads `seeder:keywords` from Redis (used as supplemental scoring keywords alongside the hardcoded `ScoringRules`).

**Regex IOC extraction** (`internal/extractor/regex.go`) — all patterns deduplicate within the document:

| IOC Type | Pattern |
|----------|---------|
| BTC P2PKH / P2SH | `[13][a-km-zA-HJ-NP-Z1-9]{25,34}` with `isValidBTC` length check |
| BTC Bech32 | `bc1[a-z0-9]{39,87}` |
| XMR | `[48][0-9AB][1-9A-HJ-NP-Za-km-z]{93,104}` (95 or 106 chars) |
| ETH | `0x[a-fA-F0-9]{40}` |
| Email | Standard RFC-style; common false-positive domains blocked |
| Onion v3 | `[a-z2-7]{56}\.onion` |
| Onion v2 | `[a-z2-7]{16}\.onion` |
| Telegram | `@[a-zA-Z0-9_]{5,32}` |
| IPv4 | Full dotted-decimal; 10.x, 172.16–31.x, 192.168.x, 127.x filtered |

**Sentry density scoring** (`internal/intelligence/sentry.go`) — see [Threat Scoring (Sentry)](#threat-scoring-sentry). Returns an `AnalysisDecision` with per-category scores, matched keywords, and per-keyword occurrence counts — all stored in ClickHouse for analytics.

**Queue push logic:**
- All records written to `hard_iocs` regardless of score.
- If `total_score ≥ 50` and URL not in `set:llm_queued`: `SADD set:llm_queued`, `ZADD queue:raw_to_llm score=total_score member=url`.
- Batch size 10; 30 s flush ticker.

### LLM Parser

**Entry point:** `cmd/llmparser/main.go`  
**Package:** `internal/llmparser/`, `internal/filter/`, `internal/textutil/`  
**Dockerfile:** `Dockerfile.llmparser`

Pulls priority-ordered URLs from the LLM queue, filters them through a 3-stage dedup/hazmat pipeline, and extracts structured threat intelligence using Ollama.

**Startup:**
1. Connects to Redis and ClickHouse.
2. Health-checks Ollama (`GET /api/version`); retries 5 × with 5 s delay. Fatal if unreachable.
3. Loads `seeder:keywords` from Redis and `data/critical-keywords.txt` from disk.
4. Initialises `FilterService` with: critical keywords + dynamic Redis keywords, hazmat file, SimHash TTL.
5. Enters the main processing loop (blocking `BZPopMax` on `queue:raw_to_llm`).

**Per-URL processing:**
1. Check `set:llm_processed` — skip if already done.
2. `WaitForOllama` — polls `/api/tags` with 5 s timeout; blocks until healthy (30 s retry interval).
3. Fetch `markdown_body` from ClickHouse `raw` table.
4. Run `FilterService.Evaluate` — see [Filter Pipeline](#filter-pipeline).
5. Run `Analyze` — see [LLM Analysis Pipeline](#llm-analysis-pipeline).
6. Insert resulting `LLMExtracted` records to ClickHouse `llm_extracted`.
7. `SADD set:llm_processed url`.

On `ErrIrrelevantContent` (content classified as directory/login by LLM): no retry, mark as processed.  
On other errors: push to `retry:raw_to_llm` sorted set with exponential backoff, preserving `OriginalScore`.

### HITL Dashboard

`dashboard` is a review-focused web worker that serves a Vite frontend and a Go API from one container.

Capabilities:
- Filter `llm_extracted` rows by `item_type` and reviewed status.
- Review each extracted chunk independently (`url + extracted_at + chunk_index`).
- Preview latest successful screenshot per URL from `screenshots`.
- Submit analyst review labels and verified fields (`title`, `item_type`, `vendor`, `price`, `description`).

Labels used by the dashboard:
- `Botnet`, `DDoS`, `Market`, `Leak`, `Ransomware`, `Malware`, `Other`.
- `Other` requires a note.

Review output is stored in `hitl_reviews` (ReplacingMergeTree) so source `llm_extracted` remains immutable.

### Screenshot Worker (Post-LLM)

A dedicated screenshot worker consumes `queue:llm_to_screenshot` and captures full-page JPEG screenshots for URLs already processed by LLM.

Behavior:
- Primary trigger: after successful LLM extraction, `llmparser` enqueues URL to `queue:llm_to_screenshot` via `PushUnique` + `set:screenshot_queued`.
- Backfill trigger: screenshot worker periodically scans `llm_extracted` for URLs missing in `screenshots` and enqueues bounded batches.
- Capture runtime: headless Chromium (`chromedp`) with Tor SOCKS5 proxy.
- Storage: screenshot bytes + metadata in ClickHouse table `screenshots`.
- Retries: transient capture errors are pushed to `retry:llm_to_screenshot` with exponential backoff; permanent URL-validation errors are stored with `capture_error` and marked processed.

> **Note:** The filter's dynamic keyword Redis key now defaults to `seeder:keywords` (same set the Seeder writes to). If you need a separate key, set `FILTER_DYNAMIC_KEYWORDS_KEY` explicitly in `.env`. A startup warning is logged when the configured set is empty.

### Supporting Infrastructure

#### Redis 7
- Message queue backbone (see [Queue System](#queue-system-redis)).
- Data persisted via AOF (`--appendonly yes`).
- Exposed on `REDIS_PORT` (default 6379) on the host for debugging.
- A commented-out `redis-insight` GUI service is included in `docker-compose.yml`.

#### Tor (`osminogin/tor-simple`)
- SOCKS5 proxy on port 9050, exposed on host.
- Configured via `tor-config/torrc`.
- New circuit every `TOR_NEW_CIRCUIT_PERIOD` seconds (default 30).
- Health-checked by Docker Compose (`curl --socks5 localhost:9050 http://check.torproject.org`); services wait for this check before starting.

#### ClickHouse (External)
- Connected via native protocol DSN (`CLICKHOUSE_DSN`).
- Not part of the Compose stack by default; a commented-out service definition is included for local use.
- All services share `rawstore.OpenConn(dsn)` helper: identical timeout (60 s dial, 300 s conn lifetime), connection pool (10 max open / 5 idle), and LZ4 compression settings.
- Each service auto-creates its required table(s) on startup via `EnsureTable`. Schema is also defined in `clickhouse-config/init-db.sql`.

#### Ollama (External)
- Accessed from Docker via `host.docker.internal:11434`.
- Expected to run on the host machine (`ollama serve`). A commented-out Docker service is included.
- Reasoning models auto-detected: names containing `deepseek-r1`, `r1`, `qwq` receive `"thinking": true`; names containing `gpt-oss` receive `"thinking": "medium"`.

---

## Queue System (Redis)

| Key | Type | Purpose | Producer | Consumer |
|-----|------|---------|----------|---------|
| `queue:urls_to_crawl` | List (FIFO) | URLs waiting to be crawled | Seeder, Crawler | Crawler |
| `queue:files_to_extract` | List (FIFO) | URLs with Markdown ready for IOC extraction | Crawler | Extractor |
| `queue:raw_to_llm` | Sorted Set (priority↑) | URLs approved for LLM; score = threat score | Extractor | LLM Parser |
| `queue:llm_to_screenshot` | List (FIFO) | URLs already processed by LLM and ready for screenshot capture | LLM Parser, Screenshot backfill | Screenshot Worker |
| `retry:urls_to_crawl` | Sorted Set | Crawl retries; score = unix timestamp when ready | Crawler | Crawler retry loop |
| `retry:files_to_extract` | Sorted Set | Extract retries | Extractor | Extractor retry loop |
| `retry:raw_to_llm` | Sorted Set | LLM retries (original score preserved) | LLM Parser | LLM Parser retry loop |
| `retry:llm_to_screenshot` | Sorted Set | Screenshot retries with exponential backoff | Screenshot Worker | Screenshot retry loop |
| `set:crawled_urls` | Set | URL-level dedup | Crawler | Crawler |
| `set:crawled_content_hash` | Set | SimHash content dedup | Crawler | Crawler |
| `set:extract_queued` | Set | Prevents double-enqueue to extractor | Crawler | Crawler |
| `set:llm_queued` | Set | Prevents double-enqueue to LLM | Extractor | Extractor |
| `set:llm_processed` | Set | Prevents re-processing by LLM | LLM Parser | LLM Parser |
| `set:screenshot_queued` | Set | Prevents double-enqueue to screenshot worker | LLM Parser, Screenshot backfill | Screenshot Worker |
| `set:screenshot_processed` | Set | Prevents duplicate screenshot processing | Screenshot Worker | Screenshot Worker |
| `seeder:keywords` | Set | Search keywords — **must be manually pre-populated** | *(manual)* | Seeder, Extractor, LLM Parser |
| `seeder:ready` | String | Signals crawler that seeder completed first cycle | Seeder | Crawler |
| `seeder:last_crawled` | Hash | Per-URL last-crawl unix timestamp (24 h recrawl gate) | Seeder | Seeder |
| `simhash:hashes` | Sorted Set | SimHash values for near-dup detection; score = expiry unix ts | LLM Parser | LLM Parser |
| `filter:dynamic_keywords` | Set | Supplemental allow-list keywords loaded at LLM Parser startup. Defaults to `seeder:keywords` (`FILTER_DYNAMIC_KEYWORDS_KEY`) | *(manual / seeder)* | LLM Parser |

**Queue helpers** (`internal/queue/queue.go`):
- `Push` / `PopJSON` — FIFO lists via `RPush` / `BLPop`.
- `PushUnique` — Lua script: atomic `SADD dedup_set + RPush queue` in a single round-trip (no TOCTOU race).
- `PushWithPriority` — Lua script: atomic `SADD dedup_set + ZADD sorted_set` in a single round-trip.
- `PopHighestPriority` / `PopHighestPriorityJSON` — native `BZPopMax` (Redis 6.2+, blocking).

**Retry behaviour:** Max 5 attempts. Exponential backoff: 1 min → 2 min → 4 min → 8 min → 16 min, capped at 1 hour. `RetryJob.OriginalScore` preserves the original priority queue score, used when reinserting into `queue:raw_to_llm` on retry. Items exceeding 5 attempts are dropped with a log message.

---

## Filter Pipeline

Used by the LLM Parser before any LLM call. Implemented in \`internal/filter/\`.

\`\`\`
Content
  │
  ▼
┌─────────────────────────────┐
│ Stage 1: Keyword Allow-List │  (Aho-Corasick, O(n))
│ data/critical-keywords.txt  │
│ + filter:dynamic_keywords   │──── NO MATCH ──► DROP
└─────────────┬───────────────┘
              │ MATCH
              ▼
┌─────────────────────────────┐
│ Stage 2: Hazmat Block-List  │  (regex word-boundary per term)
│ data/hazmat_terms.txt       │──── MATCH ──────► DROP
└─────────────┬───────────────┘
              │ NO MATCH
              ▼
┌─────────────────────────────┐
│ Stage 3: SimHash Dedup      │  (Hamming distance ≤ 3 = duplicate)
│ Redis sorted set, TTL 7d    │──── DUPLICATE ──► DROP
└─────────────┬───────────────┘
              │ NOVEL
              ▼
           PROCEED TO LLM
\`\`\`

The dedup stage can be disabled via \`SetSkipDedup(true)\` (used by the \`cleanup\` utility).

---

## Threat Scoring (Sentry)

Implemented in `internal/intelligence/sentry.go`. Computes a numeric threat score per page, stored in `hard_iocs` and used as the ZSet priority score in `queue:raw_to_llm`.

### Keyword Scoring Rules

All occurrences of each keyword in the lowercased full Markdown are counted (not just the first).

| Category | Points/Occurrence | Cap | Keywords (subset) |
|----------|-------------------|-----|------------------|
| Critical Threat | 50 | 200 | `ransomware`, `c2`, `command and control`, `exploit`, `0day`, `zero-day`, `backdoor`, `rat`, `trojan`, `malware`, `crypter`, `loader`, `stealer`, `keylogger`, `vulnerability`, `cve-`, `payload`, `reverse shell`, `rce`, `sqli`, `xss`, `shell` |
| High Interest | 20 | 100 | `leak`, `leaked`, `database leak`, `ddos`, `botnet`, `hack`, `hacked`, `breach`, `dump`, `booter`, `stresser`, `mirai`, `flood`, `amplification`, `syn flood`, `udp flood`, `http flood`, `layer7`, `l7`, `attack`, `атака`, `ддос`, `carding`, `fullz`, `cvv`, `skimmer`, `phishing kit` |
| Commerce | 1 | 10 | `buy`, `sell`, `price`, `usd`, `btc`, `eth`, `xmr`, `shop`, `store`, `payment`, `order`, `$`, `€`, `₽`, `¥` |

### IOC Bonuses (uncapped)

| IOC Type | Points Each |
|----------|------------|
| Crypto wallet (BTC/XMR/ETH) | +30 |
| Public IP address | +30 |
| Onion links | 0 (explicitly excluded) |
| Emails / Telegram handles | 0 (explicitly excluded) |

**Threshold:** `total_score ≥ 50` triggers LLM queuing. The score is the ZAdd score in `queue:raw_to_llm`; the LLM Parser always processes the highest-scoring pages first via `BZPopMax`.

---

## LLM Analysis Pipeline

Implemented in `internal/llmparser/service.go` and `internal/textutil/smart_context.go`.

### Gate 1 — Keyword String Search (0 tokens)

`strings.Contains` scan of the full Markdown against the combined keyword list (critical keywords from file + seeder keywords from Redis). Pages with zero matches are dropped instantly, no LLM call made.

### Gate 2 — Quick Classification (~1 500 tokens)

Sends the first 3 000 characters of the Markdown to Ollama with a prompt requesting a single classification word:

| Response | Meaning | Proceed? |
|----------|---------|----------|
| `THREAT` | Illegal cybersecurity content | ✓ |
| `MARKET` | Dark web market / illegal goods or services | ✓ |
| `DIRECTORY` | Link index / Hidden Wiki / search result | ✗ |
| `LOGIN` | Login/register/404/empty placeholder | ✗ |
| `OTHER` | Legal or unrelated | ✗ |

**Fail-open:** Any Ollama error during Gate 2 → proceed to Gate 3.

**Reasoning model handling:** Models with `deepseek-r1`, `r1`, `qwq`, or `gpt-oss` in their name receive `"thinking": true` (or `"thinking": "medium"` for GPT OSS) in request options. `num_predict` is NOT capped for reasoning models (the `<think>` block alone can consume hundreds of tokens). Post-processing strips `<think>...</think>` from the response; if `response` is empty, the last non-empty line of the `thinking` field is used as a fallback classification word.

### Gate 3 — Smart-Chunked Full Extraction (~5 000 tokens/chunk)

#### Smart Chunking (`internal/textutil/smart_context.go`)

1. Collect all IOC and keyword byte offsets in the Markdown.
2. Sort and deduplicate offset list.
3. Cluster offsets within 800 chars of each other.
4. Create 2 000-char windows around each cluster.
5. Merge overlapping windows up to 5 000-char max; boundaries snapped to newlines.
6. **Fallback** (`chunk_method="fallback"`): if no IOC offsets found, use first 4 000 chars.

Each chunk sent to Ollama independently → one `ThreatIntel` per relevant chunk. Chunks with `"relevant": false` are discarded.

#### ThreatIntel JSON Schema

```json
{
  "relevant": true,
  "category": "DDoS|Ransomware|Leak|Market|Botnet|Phishing|Malware|Unknown",
  "actor": "string or null",
  "intent": "Selling|Recruiting|Attacking|Advertising|Discussion",
  "price": "string or null",
  "target": "string or null",
  "botnet_name": "string or null",
  "method": "string or null",
  "port": "string or null",
  "confidence": 85,
  "summary": "one sentence summary"
}
```

`confidence` is an `int` (1–100) in `ThreatIntel` and stored in ClickHouse as `UInt8`.

#### Category → `threat_level` Mapping

| Categories | `threat_level` |
|-----------|----------------|
| `DDoS`, `Ransomware`, `Botnet`, `Malware` | `high` |
| `Leak`, `Phishing`, `Market` | `medium` |
| Everything else | `low` |

---

## ClickHouse Schema

### `raw` — Crawled Pages

| Column | Type | Notes |
|--------|------|-------|
| `url` | String | |
| `scraped_at` | DateTime | |
| `http_status` | UInt16 | |
| `html_body` | String CODEC(ZSTD) | **Always empty** — HTML is not stored; column exists for schema compatibility |
| `markdown_body` | String CODEC(ZSTD) | Converted Markdown (sole content store) |
| `content_hash` | String | `"simhash:<16-char-hex>"` for content-level dedup |

Order key: `(scraped_at, url)`

### `hard_iocs` — Regex-Extracted Indicators

| Column | Type | Notes |
|--------|------|-------|
| `url` | String | |
| `extracted_at` | DateTime | |
| `crypto_wallets` | String | JSON array of `{type, address}` |
| \`emails\` | String | JSON array |
| \`onion_links\` | String | JSON array |
| \`telegram\` | String | JSON array |
| \`ip_addresses\` | String | JSON array |
| \`total_indicators\` | UInt32 | |
| \`should_run_llm\` | Bool | Whether LLM was triggered |
| \`threat_score\` | UInt16 | Combined sentry score |
| \`critical_threat_score\` | UInt16 | |
| \`high_interest_score\` | UInt16 | |
| \`commerce_score\` | UInt16 | |
| \`ioc_score\` | UInt16 | Raw IOC bonus score |
| \`matched_keywords\` | Array(String) | |
| \`keyword_occurrences\` | Map(String, UInt32) | Per-keyword occurrence counts |

### \`llm_extracted\` — LLM Threat Intelligence

| Column | Type | Notes |
|--------|------|-------|
| \`url\` | String | |
| \`extracted_at\` | DateTime | |
| \`item_type\` | String | DDoS / Ransomware / Leak / Market / Botnet / etc. |
| \`title\` | String | One-sentence summary from LLM |
| \`vendor\` | String | Actor/seller username |
| \`contacts\` | Array(String) | |
| \`price\` | String | |
| \`currency\` | String | |
| \`description\` | String | Composed from intent, target, method, botnet fields |
| \`threat_level\` | String | \`low\` / \`medium\` / \`high\` (derived from category) |
| \`service_type\` | Array(String) | Lowercased category |
| \`source_chunk\` | String | First 1 000 chars of the chunk used |
| \`confidence\` | UInt8 | Model's confidence score (1–100) |
| \`chunk_index\` | UInt16 | 0-based chunk number |
| \`total_chunks\` | UInt16 | |
| \`chunk_method\` | String | \`smart\` / \`fallback\` / \`single\` |
| \`ioc_locations_count\` | UInt16 | |

### \`analyst_labels\` — Human-in-the-Loop Labels

| Column | Type | Notes |
|--------|------|-------|
| \`url\` | String | |
| \`label\` | Enum8 | \`Verified\`, \`FalsePositive\`, \`Duplicate\` |
| \`labeled_at\` | DateTime | |
| \`analyst_id\` | String | |

Engine: \`ReplacingMergeTree(labeled_at)\` — latest label wins on dedup.

### Materialized Views

| View | Engine | Purpose |
|------|--------|---------|
| `raw_stats` | SummingMergeTree | Page count and Markdown size per domain per day. `total_size = sum(length(markdown_body))` |
| \`threat_score_stats\` | AggregatingMergeTree | Distribution across score ranges per day |
| \`keyword_frequency_stats\` | SummingMergeTree | Per-keyword daily match counts |
| \`chunking_performance_stats\` | SummingMergeTree | Chunk method usage and IOC density per day |

---

## Configuration Reference

All configuration is via environment variables, loaded from \`.env\` by Docker Compose.

### Infrastructure

| Variable | Default | Description |
|----------|---------|-------------|
| \`REDIS_URL\` | \`redis://redis:6379\` | Redis connection URL |
| \`REDIS_PORT\` | \`6379\` | Redis host port |
| \`CLICKHOUSE_DSN\` | *(required)* | ClickHouse DSN (native protocol or HTTP) |
| \`CLICKHOUSE_RAW_TABLE\` | \`raw\` | Table name for raw crawled pages |
| \`CLICKHOUSE_IOC_TABLE\` | \`hard_iocs\` | Table name for extracted IOCs |
| \`CLICKHOUSE_LLM_TABLE\` | \`llm_extracted\` | Table name for LLM intel |

### Tor

| Variable | Default | Description |
|----------|---------|-------------|
| \`TOR_SOCKS_HOST\` | \`tor\` | Tor SOCKS5 host (Docker service name) |
| \`TOR_SOCKS_PORT\` | \`9050\` | Tor SOCKS5 port |
| \`TOR_SOCKS_PORT_EXTERNAL\` | \`9050\` | Host-mapped port for debugging |
| \`TOR_NEW_CIRCUIT_PERIOD\` | \`30\` | Seconds between new Tor circuits |

### Seeder

| Variable | Default | Description |
|----------|---------|-------------|
| \`SEEDER_ENGINES_FILE\` | \`/app/data/seeder-engines.txt\` | Path to search engines file |
| \`SEEDER_INTERVAL\` | \`1h\` | How often to re-run the search cycle |
| \`WAIT_FOR_SEEDER\` | \`true\` | Whether crawler waits for seeder's first cycle |

### LLM Parser

| Variable | Default | Description |
|----------|---------|-------------|
| \`OLLAMA_URL\` | \`http://localhost:11434\` | Ollama API endpoint |
| \`OLLAMA_MODEL\` | \`llama3.2:3b\` | Model to use; reasoning models auto-detected by name |

### Filter / Hazmat

| Variable | Default | Description |
|----------|---------|-------------|
| \`FILTER_HAZMAT_FILE\` | \`data/hazmat_terms.txt\` | Path to hazmat block-list file |
| \`CRITICAL_KEYWORDS_FILE\` | \`data/critical-keywords.txt\` | Path to critical threat keywords allow-list |
| \`FILTER_DYNAMIC_KEYWORDS_KEY\` | \`seeder:keywords\` | Redis set key for dynamic allow-list keywords (defaults to same set as the Seeder so no extra configuration is needed) |
| \`FILTER_SIMHASH_TTL\` | \`168h\` (7 days) | TTL for simhash dedup entries |

### Scaling

| Variable | Default | Description |
|----------|---------|-------------|
| \`CRAWLER_REPLICAS\` | \`1\` | Number of crawler container replicas |
| \`EXTRACTOR_REPLICAS\` | \`1\` | Number of extractor container replicas |
| \`LLMPARSER_REPLICAS\` | \`1\` | Number of LLM parser container replicas |
| \`TMPFS_SIZE\` | \`100m\` | tmpfs size per container |

---

## Data Files

All files live in \`data/\` and are bind-mounted read-only into the relevant containers.

### \`data/seeder-engines.txt\`

One search engine URL template per line. Use \`{query}\` as the placeholder for the search term. Lines starting with \`#\` and blank lines are ignored.

\`\`\`
# Example
http://somesearchengine56789.onion/search?q={query}
\`\`\`

The seeder cycles through all engines × all keywords in \`seeder:keywords\` on each interval.

### \`data/hazmat_terms.txt\`

One term per line. The hazmat filter uses whole-word regex matching (\`\b...\b\`), so partial substring matches are avoided. Lines starting with \`#\` and blank lines are ignored. Terms are case-insensitive.

### \`data/critical-keywords.txt\`

One keyword per line. Used as the allow-list gate in the filter pipeline and as Gate 1 in the LLM parser. Lines starting with \`#\` and blank lines are ignored. Keywords are matched case-insensitively. Loaded at startup by the llmparser and cleanup services via the \`CRITICAL_KEYWORDS_FILE\` env var — no recompile needed.

---

## Utility Scripts

Three helper scripts are provided for database maintenance and recovery. All compile their respective Go command on the fly before running.

### `run-requeue-failed.sh` — Retry failed LLM analyses

Identifies URLs that were queued for LLM analysis but failed processing (e.g., due to timeouts), and re-adds them to the priority queue. This tool intelligently excludes:
- URLs with successful extractions in the `llm_extracted` table
- URLs explicitly rejected by filters or marked as irrelevant by the LLM

**Important:** By default, this tool applies the current filter pipeline (keyword allow-list → hazmat block-list → SimHash dedup) to each URL before requeuing. This catches URLs that were queued before filters were properly configured and would now be rejected.

```bash
export CLICKHOUSE_DSN="tcp://localhost:9000?username=default&password=secret"
export REDIS_URL="redis://localhost:6379"     # optional, default used if unset

./run-requeue-failed.sh --dry-run              # preview URLs that would be requeued
./run-requeue-failed.sh                        # requeue all failed URLs (with filtering)
./run-requeue-failed.sh --limit 100            # requeue only first 100 URLs
./run-requeue-failed.sh --apply-filters=false  # skip filter validation (not recommended)
```

| Flag | Default | Description |
|------|---------|-------------|
| `--dry-run` | off | Preview URLs to requeue without making changes |
| `--limit N` | 0 | Maximum number of URLs to requeue (0 = no limit) |
| `--apply-filters` | `true` | Apply filter pipeline before requeuing (recommended to catch URLs that should have been filtered initially) |

**Use case:** After fixing connectivity issues (e.g., Ollama timeouts), run this to retry all URLs that failed during the outage without reprocessing successfully analyzed or legitimately filtered content. The filter pipeline ensures URLs with hazmat content (CSAM, violence) that slipped through before filters were configured are now properly excluded.

### `run-cleanup.sh` — SimHash rebuild & DB cleanup

Iterates over every row in a ClickHouse table, re-applies the full filter pipeline (keyword allow-list → hazmat block-list → SimHash dedup), and optionally deletes rows that fail the filter.

```bash
export CLICKHOUSE_DSN="tcp://localhost:9000?username=default&password=secret"
export REDIS_URL="redis://localhost:6379"     # optional, default used if unset

./run-cleanup.sh --dry-run                             # preview only
./run-cleanup.sh --clear-existing --skip-dedup         # rebuild SimHash index
./run-cleanup.sh --delete-from-db --dry-run            # preview permanent deletes
./run-cleanup.sh --delete-from-db --workers 20         # live delete, 20 workers
```

| Flag | Default | Description |
|------|---------|-------------|
| `--dry-run` | off | Print what would change; no writes |
| `--clear-existing` | off | Flush `simhash:hashes` before rebuilding |
| `--delete-from-db` | off | **Permanently** DELETE filtered rows from ClickHouse |
| `--skip-dedup` | off | Disable SimHash check (process every row through keyword/hazmat only) |
| `--batch-size N` | 100 | Rows fetched per batch |
| `--workers N` | 10 | Parallel worker goroutines |
| `--table NAME` | `raw` | ClickHouse table to process |

### `run-populate-hashes.sh` — Backfill `content_hash`

Computes and inserts SimHash values for rows that have an empty `content_hash` column (or all rows with `--force`). Useful after the `content_hash` column was added to an existing installation via `clickhouse-config/migration_add_content_hash.sql`.

```bash
export CLICKHOUSE_DSN="tcp://localhost:9000?username=default&password=secret"

./run-populate-hashes.sh --dry-run             # preview rows to update
./run-populate-hashes.sh                       # populate empty hashes
./run-populate-hashes.sh --force --workers 20  # re-hash everything, 20 workers
```

| Flag | Default | Description |
|------|---------|-------------|
| `--dry-run` | off | Preview only |
| `--force` | off | Re-hash rows that already have a `content_hash` value |
| `--batch-size N` | 1000 | Rows per batch |
| `--workers N` | 10 | Parallel workers |
| `--table NAME` | `raw` | ClickHouse table (`raw` or `hard_iocs`) |

---

## Quick Start

### Prerequisites

- Docker and Docker Compose v2
- An Ollama instance running on the host (\`ollama serve\`) with a model pulled (e.g. \`ollama pull deepseek-r1:8b\`)
- A ClickHouse instance (local or remote) with a database and user created

### Steps

\`\`\`bash
# 1. Clone and enter the repository
git clone <repo> darkweb-intel-pipeline
cd darkweb-intel-pipeline

# 2. Copy and edit the environment file
cp .env.example .env   # or edit .env directly
# Set CLICKHOUSE_DSN to your ClickHouse connection string
# Set OLLAMA_URL if Ollama is not on localhost
# FILTER_DYNAMIC_KEYWORDS_KEY defaults to seeder:keywords (no change needed in most setups)

# 3. Start Redis first and pre-populate the seeder keyword set
#    REQUIRED: the seeder reads keywords from this set; without it the pipeline
#    produces zero output and no warning is logged.
docker compose up -d redis
docker exec redis redis-cli SADD seeder:keywords \
  "ransomware" "exploit" "botnet" "ddos" "carding" "fullz" "leak" "malware" "stealer"

# 4. (Optional) Edit the search engines list
nano data/seeder-engines.txt

# 5. (Optional) Edit the hazmat block-list
nano data/hazmat_terms.txt

# 6. Build and start the full stack
docker compose up --build -d

# 7. Follow logs
docker compose logs -f seeder crawler extractor llmparser
\`\`\`

### Useful Commands

\`\`\`bash
# Check queue depths
docker exec redis redis-cli LLEN queue:urls_to_crawl
docker exec redis redis-cli LLEN queue:files_to_extract
docker exec redis redis-cli ZCARD queue:raw_to_llm

# Check / add seeder keywords at runtime
docker exec redis redis-cli SMEMBERS seeder:keywords
docker exec redis redis-cli SADD seeder:keywords "new-keyword"

# Check dedup set sizes
docker exec redis redis-cli SCARD set:crawled_urls

# Flush all queues and start fresh
docker exec redis redis-cli FLUSHDB

# Run the cleanup utility (remove old/duplicate ClickHouse records)
./run-cleanup.sh

# Populate content hashes for existing raw records
./run-populate-hashes.sh
\`\`\`

---

## Scaling

Crawler, Extractor, and LLM Parser support horizontal scaling via replica counts in \`.env\`:

\`\`\`env
CRAWLER_REPLICAS=3
EXTRACTOR_REPLICAS=2
LLMPARSER_REPLICAS=2
\`\`\`

Because all coordination goes through Redis (atomic \`SETNX\` for dedup, blocking pops for work distribution), multiple replicas of any service can run simultaneously without coordination code. The LLM Parser should typically be scaled to match the throughput of your Ollama instance.

> **Note:** The Seeder service does **not** have a \`deploy.replicas\` setting in \`docker-compose.yml\`. Running multiple seeder replicas is not recommended — they would launch concurrent search cycles over the same keyword set, producing duplicate URL pushes (bounded by the 24 h per-URL recrawl TTL, but still wasteful).

---

## Design Notes & Known Issues

### Intentional Design Choices

**Redis as message broker (not Kafka/NATS/RabbitMQ):** Redis lists provide durable FIFO queues sufficient for this workload. The sorted set for the LLM queue gives priority ordering. For the current scale, Redis is sufficient and simplifies deployment.

**Ollama external to Docker:** LLM inference requires GPU access; keeping Ollama outside the Docker stack avoids GPU passthrough complexity and allows the model to be shared with other tools concurrently.

**Fail-open on Gate 2 LLM errors:** If the quick-classify call returns an error, the parser proceeds to Gate 3 (full extraction) at higher token cost, trading cost efficiency for recall. This avoids silently losing high-value pages due to transient Ollama hiccups.

**SimHash TTL of 7 days:** Near-duplicate detection uses a rolling 7-day window, so the same content re-posted after a week is re-processed rather than permanently suppressed. Configurable via `FILTER_SIMHASH_TTL`.

**Markdown-only storage:** HTML → Markdown conversion reduces typical dark-web page size by ~10×. The `html_body` column is kept in the schema for forward compatibility but always stored as `""`.

**`MaxDepth=999` (unlimited cross-domain crawl):** The crawler follows all `.onion` links regardless of domain. The crawl frontier is the reachable dark web from each seed URL — intentionally broad.

### Known Issues & Design Gaps

| # | Severity | Issue | Impact | Suggested Fix |
|---|----------|-------|--------|---------------|
| 1 | **Critical** | `seeder:keywords` is never auto-populated. If empty, `runCycle` logs `"No keywords found"` and returns — `seeder:ready` is NEVER set, so the crawler waits indefinitely with no error | Zero crawl output; crawler hangs | At Seeder startup, `SADD seeder:keywords` from `data/critical-keywords.txt` if the set is empty; also log a prominent WARNING when found empty |

### Resolved Issues (Historical)

| # | Issue | Fix Applied |
|---|-------|-------------|
| 1 | `PopHighestPriority` busy-polled with `ZPopMax` + 100 ms sleep | Replaced with native `BZPopMax` (Redis 6.2+); pop latency dropped to near-zero |
| 2 | Retry priority inversion (`score = -attempts`) | `RetryJob` now carries `OriginalScore`; restored on re-insertion into priority queue |
| 3 | `WaitForOllama` called once per chunk | Moved to `Analyze()` entry point; called once before the chunk loop |
| 4 | `getEnvInt` dead code in `config.go` with dangling `strconv` import | Removed both |
| 5 | `.php/.asp/.aspx/.jsp` URLs filtered by crawler's `isAssetURL` | Removed script extensions from filter; legacy PHP/ASP dark-web forums now crawled |
| 6 | Two ClickHouse store implementations with divergent connection settings | Extracted `rawstore.OpenConn(dsn)` shared helper; `llmparser.Store` delegates to it |
| 7 | `FilterService.Stats()` returned only counter and drop totals | Added atomic counters (processed, dropped_keyword, dropped_hazmat, dropped_dedup); `keyword_count` and `dedup_hit_rate` now exposed |
| 8 | `extractJSON` always tried array `[` before object `{` | Now prefers whichever delimiter appears first in the LLM response |
| 9 | `CriticalThreatKeywords` hardcoded slice in `config.go` | Moved to `data/critical-keywords.txt`; loaded via `CRITICAL_KEYWORDS_FILE` env var |
| 10 | Gate 2 quick-classify only passed `THREAT`; `MARKET` pages silently dropped | Prompt updated with `MARKET` category; both `THREAT` and `MARKET` proceed to Gate 3 |
| 11 | Two ClickHouse connections opened per `llmparser` process | `llmparser.Store` now uses `rawstore.OpenConn`, sharing driver settings |
| 12 | Seeder URL regex `[a-z2-7]{56}\.onion` only matched v3 addresses; v2 silently discarded | Extended to `[a-z2-7]{16,56}\.onion` in `internal/seeder/search.go` |
| 13 | `raw_stats` materialized view used `sum(length(html_body))` — always 0 | Changed to `sum(length(markdown_body))` in `clickhouse-config/init-db.sql` |
| 14 | `FILTER_DYNAMIC_KEYWORDS_KEY` defaulted to `filter:dynamic_keywords` — a key never populated | Default changed to `seeder:keywords`; warning logged at startup when the set is empty |
| 15 | `ThreatIntel.Confidence` (`int`) stored as string `"85%"` in ClickHouse | `Confidence` changed to `uint8` in `LLMExtracted` and ClickHouse schema; `"%d%%"` format removed |
| 16 | `seeder.Monitor` created a raw `*redis.Client` alongside `queue.NewClient` — two connections to the same server | `NewMonitor` now calls `qClient.GetRedisClient()` instead of constructing a second client |
| 17 | `PushUnique` / `PushWithPriority` had a TOCTOU race: `IsInSet` check and pipeline were not atomic | Both functions replaced with Lua scripts (`redis.NewScript`) for fully atomic check-and-insert |
| 18 | `llm_extracted` ClickHouse table `ORDER BY extracted_at` only; URL-filtered queries were full scans | `ORDER BY (extracted_at, url)` in both `store.go` `EnsureTable` and `init-db.sql` |
| 19 | `cmd/seeder/main.go` used mixed indentation (4-space and tabs) | Reformatted to tabs throughout; passes `gofmt` |
| 20 | `cmd/llmparser/main.go` fatal error contained hard-coded SSH tunnel hint | Replaced with generic troubleshooting message referencing `OLLAMA_URL` |
