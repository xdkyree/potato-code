# Dark Web Intelligence Pipeline

MSc thesis project at TU Delft for discovering and analyzing DDoS-for-hire / booter ecosystem content on the dark web.

The project implements a modular research pipeline spanning discovery and crawling, deterministic filtering, LLM-based structured extraction, browser and screenshot automation, ClickHouse storage, Redis-backed work queues, and analyst-in-the-loop verification.

## Results

- **389,006 raw URLs processed**
- **301 DDoS-related records confirmed through analyst review**

These figures describe the thesis dataset and review outcome; they are not production-deployment or model-accuracy claims.

## Architecture

```mermaid
flowchart LR
    A["Seeder / discovery"] --> B["Redis queues"]
    B --> C["Tor crawler"]
    C --> D["ClickHouse raw content"]
    D --> E["IOC extraction and filtering"]
    E --> B
    B --> F["LLM structured extraction"]
    F --> G["ClickHouse findings"]
    G --> H["Browser / screenshot worker"]
    G --> I["Analyst review dashboard"]
    H --> I
    I --> J["HITL review records"]
```

## What this system does
This pipeline discovers `.onion` pages, crawls and normalizes their content, extracts hard indicators (IOCs), prioritizes/filters pages, runs LLM-based threat parsing, captures screenshots, and serves a human review dashboard.

Data backbone:
- Redis: queues, retry queues, dedup/process sets.
- ClickHouse: raw content, hard IOCs, LLM extractions, screenshots, HITL reviews.
- Tor SOCKS5: all crawl/screenshot network traffic.
- Ollama: local/external LLM inference endpoint.

## Components (role, decision, impact)
| Component | Entry Point | Main Decision Logic | Impact |
|---|---|---|---|
| Seeder | cmd/seeder/main.go | Uses keyword-driven engine search (`seeder:keywords`) and sets `seeder:ready` only after first successful cycle | Controls whether crawling can start; empty keywords can stall full pipeline |
| Crawler | cmd/crawler/main.go | URL hazmat pre-drop (queued + discovered links), raw-HTML hazmat precheck before markdown conversion, semantic SimHash dedup before DB save + exact content-hash dedup, access-queue solver fallback | Cuts fetch/conversion waste on unsafe pages, reduces redundant crawl load, improves protected-page success |
| Extractor | cmd/extractor/main.go | Regex IOC extraction + weighted threat scoring; queues only score >= 50 to LLM | Keeps LLM queue focused on high-value content |
| LLM Parser | cmd/llmparser/main.go | URL hazmat pre-drop before DB fetch, then 3-stage content filter (keywords, hazmat, dedup) before LLM; chunked extraction and retry routing | Cuts DB/LLM cost, reduces noise, improves intelligence quality |
| Screenshot Worker | cmd/screenshot/main.go | Captures only post-LLM URLs; periodic backfill for missed captures | Ensures visual evidence for reviewed items |
| Dashboard API + UI | cmd/dashboard/main.go + web/dashboard | Exposes stats/review endpoints and static HITL frontend | Human verification loop and operational observability |
| Cleanup Tool | helpers/cmd/cleanup/main.go | Re-applies filter logic in bulk, optional DB deletion | Data hygiene, dedup reset, post-hoc cleanup |
| Populate Hashes Tool | helpers/cmd/populate-hashes/main.go | Parallel backfill/recompute of `content_hash` | Improves dedup quality for historical rows |
| Requeue Failed Tool | helpers/cmd/requeue-failed/main.go | Finds queued-but-unprocessed LLM URLs and requeues with optional re-filter | Recovers from transient LLM/infra failures |
| Telegram IOC Cleanup Tool | helpers/cmd/clean-telegram-iocs/main.go | Re-applies Telegram handle sanitization rules to historical IOC rows | Corrects legacy false positives |

## Runtime parameters (value and impact)
Values below are code defaults unless marked "required".

### Core connectivity
| Parameter | Value | Impact |
|---|---|---|
| CLICKHOUSE_DSN | required | Pipeline cannot start without DB connectivity |
| REDIS_URL | `redis://localhost:6379` (seeder uses `redis://redis:6379`) | Queue/retry/dedup backbone; wrong value breaks inter-service flow |
| OLLAMA_URL | `http://localhost:11434` | LLM parser health/check and inference target |
| OLLAMA_MODEL | `llama3.2:3b` | Extraction behavior, speed, and quality |

### Table names
| Parameter | Value | Impact |
|---|---|---|
| CLICKHOUSE_RAW_TABLE | `raw` | Crawler write + extractor/llm read source |
| CLICKHOUSE_IOC_TABLE | `hard_iocs` | Extractor IOC sink |
| CLICKHOUSE_LLM_TABLE | `llm_extracted` | LLM sink + screenshot backfill source |
| CLICKHOUSE_SCREENSHOT_TABLE | `screenshots` | Screenshot sink + dashboard preview source |
| CLICKHOUSE_HITL_TABLE | `hitl_reviews` | Human review sink |
| CLICKHOUSE_HARD_IOCS_TABLE | `hard_iocs` | Used by requeue utility for correlation |

### Tor / network behavior
| Parameter | Value | Impact |
|---|---|---|
| TOR_SOCKS_HOST | `tor` | Proxy host for crawl/screenshot traffic |
| TOR_SOCKS_PORT | `9050` | Proxy port; mismatch causes network failures |
| WAIT_FOR_SEEDER | `true` | Crawler blocks until seeder signals readiness |
| TOR_SOCKS_PORT_EXTERNAL (compose) | `9050` | Host exposure for SOCKS debugging |
| TOR_NEW_CIRCUIT_PERIOD (compose) | `30` | Tor circuit rotation frequency |

### Seeder behavior
| Parameter | Value | Impact |
|---|---|---|
| SEEDER_INTERVAL | `1h` | Discovery cadence for new crawl targets |
| SEEDER_ENGINES_FILE | `/app/data/seeder-engines.txt` | Search engine source list; bad file means no seed URLs |

### Filter behavior (LLM gate)
| Parameter | Value | Impact |
|---|---|---|
| FILTER_HAZMAT_FILE | `data/hazmat_terms.txt` | Blocklist source for content rejection |
| CRITICAL_KEYWORDS_FILE | `data/critical-keywords.txt` | Allow-list source for relevance gate |
| FILTER_DYNAMIC_KEYWORDS_KEY | `seeder:keywords` | Dynamic keyword set loaded from Redis |
| FILTER_SIMHASH_TTL | `7d` | Dedup memory horizon for near-duplicate suppression |
| CRAWLER_SIMHASH_SET_KEY | `crawler:simhash` | Redis sorted-set key used by crawler semantic dedupe before ClickHouse insert |

### Screenshot behavior
| Parameter | Value | Impact |
|---|---|---|
| SCREENSHOT_USER_AGENT | Firefox-like UA | Affects site rendering/anti-bot behavior |
| SCREENSHOT_CAPTURE_TIMEOUT_SECONDS | `90` | Upper bound per-capture runtime |
| SCREENSHOT_RENDER_WAIT_SECONDS | `2` | Wait for late-loaded DOM before capture |
| SCREENSHOT_JPEG_QUALITY | `80` | Size vs readability tradeoff |
| SCREENSHOT_BATCH_SIZE | `5` | Insert throughput vs memory pressure |
| SCREENSHOT_BACKFILL_INTERVAL_SECONDS | `300` | Frequency of missed-screenshot recovery |
| SCREENSHOT_BACKFILL_LIMIT | `100` | Max candidates enqueued per backfill cycle |

### Dashboard behavior
| Parameter | Value | Impact |
|---|---|---|
| HITL_ADDR | `:8090` | API/UI bind address |
| HITL_STATIC_DIR | `web/dashboard/dist` | Served SPA bundle location |
| HITL_ALLOWED_ORIGINS | `http://localhost:5173,http://localhost:8090` | CORS gate for browser clients |

### Scale/deploy knobs (compose)
| Parameter | Value | Impact |
|---|---|---|
| CRAWLER_REPLICAS | `1` | Parallel crawl throughput |
| EXTRACTOR_REPLICAS | `1` | IOC extraction throughput |
| LLMPARSER_REPLICAS | `1` | LLM throughput and queue drain rate |
| SEEDER_REPLICAS | `1` | Discovery redundancy/cadence |
| SCREENSHOT_REPLICAS | `1` | Capture throughput |
| HITL_DASHBOARD_PORT | `8090` | Host UI/API exposure |

### Worker batching knobs
| Parameter | Value | Impact |
|---|---|---|
| CRAWLER_BATCH_SIZE | `10` | Number of crawled pages buffered before DB insert |
| CRAWLER_BATCH_TIMEOUT | `30s` | Max wait before crawler flushes partial batch |
| EXTRACTOR_BATCH_SIZE | `10` | Number of HardIOC rows buffered before DB insert |
| EXTRACTOR_BATCH_TIMEOUT | `30s` | Max wait before extractor flushes partial batch |
| LLMPARSER_BATCH_SIZE | `10` | Number of LLM extraction rows buffered before DB insert |
| LLMPARSER_BATCH_TIMEOUT | `30s` | Max wait before llmparser flushes partial batch |

### Utility flags
| Tool | Key Flags | Impact |
|---|---|---|
| cleanup | `--dry-run --batch-size --clear-existing --table --delete-from-db --workers --skip-dedup` | Safe preview, bulk cleanup strategy, optional destructive pruning |
| populate-hashes | `--dry-run --table --workers --batch-size --force` | Controlled backfill/recompute of dedup hashes |
| requeue-failed | `--dry-run --limit --apply-filters` | Recovery scope and whether to re-validate before requeue |
| clean-telegram-iocs | `--dry-run --batch-size --workers` | Migration safety/performance controls |

## End-to-end logic (decision and impact)
| Stage | Decision | Why | Impact |
|---|---|---|---|
| Seed gating | Crawler waits for `seeder:ready` | Prevents crawl startup with empty target supply | Safer boot order, but can dead-wait if keywords missing |
| URL dedup | `set:crawled_urls` check before fetch | Avoid recrawling same URL repeatedly | Saves Tor bandwidth and queue time |
| URL hazmat prefilter (crawler) | `ContainsHazmatTermInURL` on dequeued URLs and discovered links | Reject obvious unsafe URLs before fetch/requeue | Lower network load, faster queue turnover |
| Content hazmat precheck (crawler) | Raw HTML hazmat check before markdown conversion | Avoid conversion and downstream work on obvious unsafe pages | Lower CPU usage and latency for rejected pages |
| Content dedup (crawler semantic) | SimHash Hamming-distance check before DB insert using `CRAWLER_SIMHASH_SET_KEY` | Suppress near-duplicate pages before raw storage | Lower ClickHouse storage and downstream workload |
| Content dedup (crawler exact) | `set:crawled_content_hash` exact hash check | Block exact duplicate content payloads | Additional protection against repeated inserts |
| Anti-bot fallback | Browser solver on queue/protection pages | Handles JS/cookie challenge pages | Raises capture rate on guarded onion sites |
| IOC extraction | Regex hard indicators from markdown | Fast deterministic signal extraction | Produces structured evidence for scoring |
| Threat prioritization | Score threshold `>= 50` for LLM queue | Keep expensive LLM stage focused | Better cost/performance and queue quality |
| URL hazmat prefilter (LLM) | `EvaluateURL` before ClickHouse `GetByURL` | Drop obvious unsafe URLs before DB/content processing | Lower DB reads and LLM-stage pressure |
| LLM prefilter stage 1 | Keyword allow-list gate | Drop irrelevant text without token spend | Major token/latency reduction |
| LLM prefilter stage 2 | Hazmat block-list gate | Exclude undesired content classes | Cleaner intelligence output |
| LLM prefilter stage 3 | SimHash near-dup check | Prevent repeated semantic analysis | Further cost and noise reduction |
| Priority processing | `queue:raw_to_llm` as sorted set with score | Process highest-risk pages first | Better analyst value under backlog |
| Retry policy | Exponential backoff, max retries | Handle transient failures while bounding loops | Pipeline resilience without infinite churn |
| Screenshot backfill | Periodic enqueue of missing captures | Recover from transient or pipeline misses | Improves review completeness |
| HITL review model | Immutable extraction + separate review table | Preserve raw model output and analyst corrections | Auditable human override trail |

## Queue and storage contracts
Redis keys are defined centrally in internal/queue/queue.go:
- Main queues: `queue:urls_to_crawl`, `queue:files_to_extract`, `queue:raw_to_llm` (priority), `queue:llm_to_screenshot`
- Retry queues: `retry:urls_to_crawl`, `retry:files_to_extract`, `retry:raw_to_llm`, `retry:llm_to_screenshot`
- Sets: `set:crawled_urls`, `set:crawled_content_hash`, `set:extract_queued`, `set:llm_queued`, `set:llm_processed`, `set:filtered_out`, `set:screenshot_queued`, `set:screenshot_processed`

Primary ClickHouse tables are ensured at service startup via `EnsureTable` logic:
- `raw`, `hard_iocs`, `llm_extracted`, `screenshots`, `hitl_reviews`

## Dashboard API contracts
Server endpoints in cmd/dashboard/main.go:
- `GET /healthz`: service health
- `GET /api/stats`: ClickHouse counts + Redis queue/retry/dedup stats
- `GET /api/reviews`: list review items (`label_status`, `item_type`, `q`, `limit`, `offset`)
- `POST /api/reviews`: upsert analyst review payload
- `GET /api/screenshot?url=...`: screenshot bytes for selected URL

Frontend in web/dashboard:
- Overview: live KPI/cards/charts for pipeline pressure and throughput
- Review: screenshot-assisted per-item analyst labeling and field verification

## Known operational risks (current)
- helpers/scripts/show_last_screenshot.sh requires CLICKHOUSE_DSN from environment; avoid exporting credentials in shell history/process tables.
- Dockerized workers run compiled binaries from images. `docker compose restart` does not apply source changes; use `docker compose up -d --build <service>` after code updates.

## Hazmat log markers
- `HAZMAT-URL`: URL-level prefilter drop (before crawl fetch).
- `HAZMAT-CONTENT`: Post-fetch content-level drop (raw HTML precheck and/or markdown content check).

## Full file index
Detailed file-level table is in FILE_TABLE.md.
