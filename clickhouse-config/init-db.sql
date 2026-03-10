-- Initial schema for Dark Web Intelligence Pipeline
-- This file is automatically executed when ClickHouse starts for the first time

-- Create main database
CREATE DATABASE IF NOT EXISTS darkweb;

-- Use the database
USE darkweb;

-- Raw crawled pages table
CREATE TABLE IF NOT EXISTS raw (
    url String,
    scraped_at DateTime DEFAULT now(),
    http_status UInt16,
    html_body String CODEC(ZSTD(1)),
    markdown_body String CODEC(ZSTD(1)),
    content_hash String DEFAULT ''
) ENGINE = MergeTree
ORDER BY (scraped_at, url)
SETTINGS index_granularity = 8192
COMMENT 'Raw HTML pages scraped from dark web sites with content similarity hash for deduplication';

-- Hard IOCs table (regex-extracted indicators)
CREATE TABLE IF NOT EXISTS hard_iocs (
    url String,
    extracted_at DateTime DEFAULT now(),
    crypto_wallets String,
    emails String,
    onion_links String,
    telegram String,
    ip_addresses String,
    total_indicators UInt32,
    should_run_llm Bool,
    
    -- Density-based scoring fields
    threat_score UInt16 DEFAULT 0,
    critical_threat_score UInt16 DEFAULT 0,
    high_interest_score UInt16 DEFAULT 0,
    commerce_score UInt16 DEFAULT 0,
    ioc_score UInt16 DEFAULT 0,
    
    -- Keyword matching details
    matched_keywords Array(String),
    keyword_occurrences Map(String, UInt32)
) ENGINE = MergeTree
ORDER BY (extracted_at, url)
SETTINGS index_granularity = 8192
COMMENT 'Hard indicators (IOCs) extracted via regex from crawled pages with density-based threat scoring';

-- LLM extracted intelligence table (for future use)
CREATE TABLE IF NOT EXISTS llm_extracted (
    url String,
    extracted_at DateTime,
    item_type String,
    title String,
    vendor String,
    contacts Array(String),
    price String,
    currency String,
    description String,
    threat_level String,
    service_type Array(String),
    source_chunk String,
    confidence UInt8 DEFAULT 0,
    
    -- Smart chunking metadata
    chunk_index UInt16 DEFAULT 0,
    total_chunks UInt16 DEFAULT 1,
    chunk_method String DEFAULT 'unknown',
    ioc_locations_count UInt16 DEFAULT 0
) ENGINE = MergeTree
ORDER BY (extracted_at, url)
SETTINGS index_granularity = 8192
COMMENT 'LLM-extracted threat intelligence from crawled pages with smart chunking metadata';

-- Full-page screenshots captured after LLM analysis
CREATE TABLE IF NOT EXISTS screenshots (
    url String,
    captured_at DateTime DEFAULT now(),
    format LowCardinality(String) DEFAULT 'jpeg',
    width UInt32,
    height UInt32,
    file_size_bytes UInt64,
    image_blob String CODEC(ZSTD(3)),
    capture_error String DEFAULT '',
    source_extracted_at DateTime DEFAULT now()
) ENGINE = MergeTree
ORDER BY (captured_at, url)
SETTINGS index_granularity = 8192
COMMENT 'Full-page screenshots captured from URLs that were processed by the LLM stage';

-- HITL review records (per llm_extracted row/chunk)
CREATE TABLE IF NOT EXISTS hitl_reviews (
    url String,
    extracted_at DateTime,
    chunk_index UInt16,
    reviewed_at DateTime DEFAULT now(),
    analyst_id String,
    label String,
    verified_title String,
    verified_item_type String,
    verified_vendor String,
    verified_price String,
    verified_description String,
    note String
) ENGINE = ReplacingMergeTree(reviewed_at)
ORDER BY (url, extracted_at, chunk_index)
SETTINGS index_granularity = 8192
COMMENT 'Human review output per extracted LLM chunk with analyst-verified fields';

-- Create materialized view for basic statistics
CREATE MATERIALIZED VIEW IF NOT EXISTS raw_stats
ENGINE = SummingMergeTree
ORDER BY (date, domain)
AS SELECT
    toDate(scraped_at) AS date,
    domain(url) AS domain,
    count() AS page_count,
    sum(length(markdown_body)) AS total_size
FROM raw
GROUP BY date, domain;

-- Materialized view for threat score analytics
CREATE MATERIALIZED VIEW IF NOT EXISTS threat_score_stats
ENGINE = AggregatingMergeTree
ORDER BY (date, score_range)
AS SELECT
    toDate(extracted_at) AS date,
    multiIf(
        threat_score = 0, 'no_score',
        threat_score < 50, 'below_threshold',
        threat_score < 100, 'low_priority',
        threat_score < 200, 'medium_priority',
        'high_priority'
    ) AS score_range,
    count() AS page_count,
    avgState(threat_score) AS avg_score,
    maxState(threat_score) AS max_score,
    sumState(should_run_llm) AS llm_queued_count
FROM hard_iocs
GROUP BY date, score_range;

-- Materialized view for keyword frequency analytics
CREATE MATERIALIZED VIEW IF NOT EXISTS keyword_frequency_stats
ENGINE = SummingMergeTree
ORDER BY (date, keyword)
AS SELECT
    toDate(extracted_at) AS date,
    arrayJoin(matched_keywords) AS keyword,
    count() AS match_count
FROM hard_iocs
WHERE length(matched_keywords) > 0
GROUP BY date, keyword;

-- Materialized view for chunking method performance
CREATE MATERIALIZED VIEW IF NOT EXISTS chunking_performance_stats
ENGINE = SummingMergeTree
ORDER BY (date, chunk_method)
AS SELECT
    toDate(extracted_at) AS date,
    chunk_method,
    count() AS extraction_count,
    sum(total_chunks) AS total_chunks_created,
    avg(total_chunks) AS avg_chunks_per_page,
    sum(ioc_locations_count) AS total_ioc_locations_used
FROM llm_extracted
GROUP BY date, chunk_method;

-- Analyst labels table for HITL review and labeling
CREATE TABLE IF NOT EXISTS analyst_labels (
    url String,
    label Enum8('Verified' = 1, 'FalsePositive' = 2, 'Duplicate' = 3),
    labeled_at DateTime DEFAULT now(),
    analyst_id String DEFAULT ''
) ENGINE = ReplacingMergeTree(labeled_at)
ORDER BY url
SETTINGS index_granularity = 8192
COMMENT 'Human-in-the-loop labels for threat verification and false positive marking';
