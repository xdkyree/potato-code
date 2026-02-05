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
    html_body String CODEC(ZSTD(1))
) ENGINE = MergeTree
ORDER BY (scraped_at, url)
SETTINGS index_granularity = 8192
COMMENT 'Raw HTML pages scraped from dark web sites';

-- LLM extracted intelligence table (for future use)
CREATE TABLE IF NOT EXISTS llm_extracted (
    url String,
    processed_at DateTime DEFAULT now(),
    threat_type String,
    confidence Float32,
    raw_json String,
    contacts Array(String),
    keywords Array(String)
) ENGINE = MergeTree
ORDER BY (processed_at, url)
SETTINGS index_granularity = 8192
COMMENT 'LLM-extracted threat intelligence from crawled pages';

-- Create materialized view for basic statistics
CREATE MATERIALIZED VIEW IF NOT EXISTS raw_stats
ENGINE = SummingMergeTree
ORDER BY (date, domain)
AS SELECT
    toDate(scraped_at) AS date,
    domain(url) AS domain,
    count() AS page_count,
    sum(length(html_body)) AS total_size
FROM raw
GROUP BY date, domain;
