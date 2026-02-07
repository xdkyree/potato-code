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
    markdown_body String CODEC(ZSTD(1))
) ENGINE = MergeTree
ORDER BY (scraped_at, url)
SETTINGS index_granularity = 8192
COMMENT 'Raw HTML pages scraped from dark web sites';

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
    should_run_llm Bool
) ENGINE = MergeTree
ORDER BY (extracted_at, url)
SETTINGS index_granularity = 8192
COMMENT 'Hard indicators (IOCs) extracted via regex from crawled pages';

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
    confidence String
) ENGINE = MergeTree
ORDER BY extracted_at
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
