# File Table

Current file-level inventory of the repository.

## Top level
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| .dockerignore | Docker context pruning | Excludes docs/data/scripts/secrets/binaries from build context |
| .gitignore | VCS ignore list | Local/build/runtime artifact exclusions |
| docker-compose.yml | Service orchestration | REDIS_URL, CLICKHOUSE_DSN, TOR_*, replica counts, dashboard vars |
| Dockerfile.crawler | Crawler image build | Builds cmd/crawler binary + Chromium runtime |
| Dockerfile.extractor | Extractor image build | Builds cmd/extractor binary |
| Dockerfile.llmparser | LLM parser image build | Builds cmd/llmparser binary |
| Dockerfile.screenshot | Screenshot image build | Builds cmd/screenshot binary + Chromium runtime |
| Dockerfile.seeder | Seeder image build | Builds cmd/seeder binary |
| Dockerfile.dashboard | Dashboard image build | Builds web/dashboard + cmd/dashboard binary |
| go.mod | Go module definition | ClickHouse, Redis, chromedp, ahocorasick, html-to-markdown deps |
| go.sum | Dependency lock/checksum | Go module integrity |
| README.md | System summary | Components, parameters, logic decisions |
| FILE_TABLE.md | This document | File inventory |
| helpers/cmd/cleanup/main.go | Batch cleanup utility | flags: dry-run, batch-size, clear-existing, table, delete-from-db, workers, skip-dedup |
| helpers/cmd/populate-hashes/main.go | Hash population utility | flags: dry-run, table, workers, batch-size, force |
| helpers/cmd/requeue-failed/main.go | Failed LLM requeue utility | flags: dry-run, limit, apply-filters; CLICKHOUSE/REDIS params |
| helpers/cmd/clean-telegram-iocs/main.go | Telegram IOC migration utility | flags: dry-run, batch-size, workers |
| helpers/scripts/run-cleanup.sh | Cleanup wrapper | CLICKHOUSE_DSN, REDIS_URL, cleanup flags |
| helpers/scripts/run-populate-hashes.sh | Hash backfill wrapper | CLICKHOUSE_DSN, populate-hashes flags |
| helpers/scripts/run-requeue-failed.sh | Requeue wrapper | CLICKHOUSE_DSN, REDIS_URL |
| helpers/scripts/run-clean-telegram-iocs.sh | IOC migration wrapper | CLICKHOUSE_DSN |
| helpers/scripts/show_last_screenshot.sh | Screenshot helper | Reads CLICKHOUSE_DSN from environment and fetches latest image |
| helpers/research/notes.txt | Sample intelligence text | No runtime linkage |
| helpers/research/thesis_results.ipynb | Analysis notebook | Offline data exploration/plots |

## cmd
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| cmd/seeder/main.go | Seeder worker entrypoint | REDIS_URL, TOR_SOCKS_HOST, TOR_SOCKS_PORT, SEEDER_INTERVAL, SEEDER_ENGINES_FILE |
| cmd/crawler/main.go | Crawler worker entrypoint | REDIS_URL, TOR_*, CLICKHOUSE_DSN, CLICKHOUSE_RAW_TABLE, WAIT_FOR_SEEDER; URL hazmat pre-drop, raw-HTML hazmat precheck, content-hash dedup |
| cmd/extractor/main.go | IOC extractor worker entrypoint | REDIS_URL, CLICKHOUSE_DSN, CLICKHOUSE_RAW_TABLE, CLICKHOUSE_IOC_TABLE |
| cmd/llmparser/main.go | LLM parser worker entrypoint | REDIS_URL, OLLAMA_URL, OLLAMA_MODEL, CLICKHOUSE_*_TABLE; URL hazmat pre-drop before ClickHouse fetch |
| cmd/screenshot/main.go | Screenshot worker entrypoint | REDIS_URL, CLICKHOUSE_DSN, SCREENSHOT_* params, TOR_* |
| cmd/dashboard/main.go | HITL API + static server entrypoint | CLICKHOUSE_DSN, HITL_ADDR, HITL_STATIC_DIR, HITL_ALLOWED_ORIGINS, REDIS_URL |

## data
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| data/critical-keywords.txt | Allow-list keywords | Consumed by filter + LLM relevance gate |
| data/hazmat_terms.txt | Block-list terms | Consumed by hazmat filter |
| data/seeder-engines.txt | Engine templates | Consumed by seeder search (`{query}` placeholder) |

## internal/config
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| internal/config/config.go | Shared config utilities | FILTER_HAZMAT_FILE, CRITICAL_KEYWORDS_FILE, FILTER_DYNAMIC_KEYWORDS_KEY, FILTER_SIMHASH_TTL |

## internal/contenthash
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| internal/contenthash/simhash.go | Similarity hashing | 64-bit simhash generation used by dedup paths |

## internal/crawler
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| internal/crawler/job.go | Queue payload types | Crawl job structure (url/depth) |
| internal/crawler/types.go | Crawler domain types | Target/result/config contracts |
| internal/crawler/service.go | Crawl logic | URL extraction, link discovery, access-queue handling |

## internal/extractor
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| internal/extractor/htmlconvert.go | HTML->Markdown/text | Normalization before IOC/LLM stages |
| internal/extractor/regex.go | IOC extraction logic | Wallet/email/onion/telegram/ip regex + validation |

## internal/filter
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| internal/filter/types.go | Contracts | FilterResult, RedisClient, FileLoader |
| internal/filter/file_loader.go | File IO abstraction | OS and mock loaders |
| internal/filter/keywords.go | Keyword allow-list gate | Aho-Corasick matching |
| internal/filter/hazmat.go | Hazmat block gate | Word-boundary matching + URL normalization/compact matching + URL-specific needles/short-token indicators |
| internal/filter/dedup.go | Near-dup gate | SimHash + TTL-backed dedup check |
| internal/filter/redis_adapter.go | Redis bridge | Dynamic keywords + simhash storage operations |
| internal/filter/service.go | Filter orchestration | Stage order/drop reasons + lightweight `EvaluateURL` hazmat precheck |

## internal/hitl
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| internal/hitl/types.go | HITL types | Review keys/items/upsert payloads/allowed labels |
| internal/hitl/service.go | HITL service logic | Validation helpers and service wrappers |
| internal/hitl/store.go | HITL storage/query layer | List/review upsert/stats over ClickHouse |

## internal/intelligence
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| internal/intelligence/sentry.go | Threat scoring | Weighted category scoring and queue threshold decisions |

## internal/llmparser
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| internal/llmparser/types.go | LLM output types | Structured extraction fields + chunk metadata |
| internal/llmparser/store.go | LLM storage layer | Writes llm_extracted rows |
| internal/llmparser/service.go | LLM service logic | Ollama health/calls/parse flow |

## internal/queue
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| internal/queue/queue.go | Queue/retry abstraction | Queue names, dedup set names, atomic push scripts, retry backoff |

## internal/rawstore
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| internal/rawstore/types.go | Storage types | Shared row/store structs |
| internal/rawstore/clickhouse_store.go | ClickHouse adapter | OpenConn, EnsureTable, GetByURL, InsertBatch |

## internal/screenshot
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| internal/screenshot/types.go | Screenshot types | Job/Record/Result contracts |
| internal/screenshot/service.go | Capture logic | Chromedp capture over Tor with render wait/quality settings |
| internal/screenshot/store.go | Screenshot storage | Ensure table, insert batches, backfill candidate query |

## internal/seeder
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| internal/seeder/search.go | Engine search logic | Loads templates, queries over Tor, extracts onion URLs |
| internal/seeder/monitor.go | Seeder scheduling | Periodic cycle, recrawl windows, ready signaling |

## internal/solver
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| internal/solver/solver.go | Browser-based challenge bypass | Headless navigation and cookie extraction for protected pages |

## internal/textutil
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| internal/textutil/preprocess.go | LLM pre-cleaning | Removes binary/image-heavy noise |
| internal/textutil/smart_context.go | Smart chunking | Context windows around IOC/keyword locations |

## internal/torhttp
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| internal/torhttp/client.go | Tor HTTP client | SOCKS5 transport, cookie jar, TLS/timeout behavior |

## config
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| config/tor/torrc | Tor daemon config | `SocksPort 0.0.0.0:9050`, `Log notice stdout` |

## web/dashboard root
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| web/dashboard/index.html | SPA host | Root mount element |
| web/dashboard/package.json | Frontend manifest | React/Vite/Tailwind/Recharts dependencies + scripts |
| web/dashboard/package-lock.json | Frontend lockfile | Exact npm dependency graph |
| web/dashboard/tsconfig.json | TypeScript config | Build/type-check behavior |
| web/dashboard/vite.config.ts | Build config | Alias `@` -> src, dev port 5173, dist output |
| web/dashboard/tailwind.config.js | Tailwind config | Theme variables and content globs |
| web/dashboard/postcss.config.js | PostCSS config | Tailwind + autoprefixer |

## web/dashboard/public
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| web/dashboard/public/favicon.svg | Static icon | Browser tab icon |
| web/dashboard/public/potato.svg | Static icon | Branding asset |

## web/dashboard/src
| File | Role | Key Parameters / Interfaces |
|---|---|---|
| web/dashboard/src/main.tsx | React bootstrap | Creates root and renders App |
| web/dashboard/src/App.tsx | Shell and route switch | Overview/Review local view state |
| web/dashboard/src/styles.css | Theme/style tokens | CSS vars for light/dark palette |
| web/dashboard/src/lib/utils.ts | UI utility | `cn()` class merge helper |
| web/dashboard/src/components/PotatoIcon.tsx | Logo component | SVG rendering |
| web/dashboard/src/pages/DashboardPage.tsx | Operations overview page | Polls `/api/stats` and renders KPIs/charts |
| web/dashboard/src/pages/HitlPage.tsx | Analyst review page | Calls `/api/reviews` + `/api/screenshot`, submits review updates |
| web/dashboard/src/components/ui/badge.tsx | UI primitive | Variant badge styles |
| web/dashboard/src/components/ui/button.tsx | UI primitive | Variant button styles |
| web/dashboard/src/components/ui/card.tsx | UI primitive | Card wrapper components |
| web/dashboard/src/components/ui/chart.tsx | UI primitive | Recharts wrappers/tooltip helpers |
| web/dashboard/src/components/ui/primitives.tsx | UI utility primitives | Input/Textarea/Select + re-exports |
| web/dashboard/src/components/ui/scroll-area.tsx | UI primitive | Scroll area wrapper |
| web/dashboard/src/components/ui/separator.tsx | UI primitive | Horizontal/vertical separator |
| web/dashboard/src/components/ui/skeleton.tsx | UI primitive | Loading placeholders |
| web/dashboard/src/components/ui/tabs.tsx | UI primitive | Tab wrappers |
