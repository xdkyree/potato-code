#!/bin/bash

# Database Cleanup & Simhash Update Script
# This script rebuilds simhashes and filters content based on the new filter pipeline

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
cd "$REPO_ROOT"

echo "==================================================================="
echo "  Database Cleanup & Simhash Update Tool"
echo "==================================================================="
echo ""

# Parse arguments first to handle --help
for arg in "$@"; do
    if [ "$arg" = "--help" ] || [ "$arg" = "-h" ]; then
        echo "Usage: $0 [OPTIONS]"
        echo ""
        echo "Options:"
        echo "  --dry-run           Run in dry-run mode (no changes made)"
        echo "  --clear-existing    Clear existing simhash data before rebuilding"
        echo "  --delete-from-db    DELETE filtered content from database (PERMANENT)"
        echo "  --skip-dedup        Skip deduplication checks (recommended for cleanup)"
        echo "  --batch-size N      Process N records per batch (default: 100)"
        echo "  --workers N         Number of parallel workers (default: 10)"
        echo "  --table NAME        ClickHouse table to process (default: raw)"
        echo "  --help, -h          Show this help message"
        echo ""
        echo "Environment variables:"
        echo "  CLICKHOUSE_DSN      Required - ClickHouse connection string"
        echo "  REDIS_URL           Optional - Redis connection URL (default: redis://localhost:6379)"
        echo ""
        echo "Examples:"
        echo "  $0 --dry-run                        # Preview what would be cleaned"
        echo "  $0 --clear-existing                 # Clear and rebuild all simhashes"
        echo "  $0 --delete-from-db --dry-run       # Preview database deletions"
        echo "  $0 --delete-from-db --clear-existing # FULL cleanup with DB deletion"
        echo "  $0 --workers 20                     # Use 20 parallel workers for faster processing"
        echo "  $0 --batch-size 50                  # Process in smaller batches"
        exit 0
    fi
done

# Check if CLICKHOUSE_DSN is set
if [ -z "$CLICKHOUSE_DSN" ]; then
    echo "❌ Error: CLICKHOUSE_DSN environment variable is not set"
    echo "Please set it like: export CLICKHOUSE_DSN='tcp://...:9000?username=...'"
    exit 1
fi

# Build the cleanup tool
echo "📦 Building cleanup tool..."
mkdir -p bin
go build -o bin/cleanup ./helpers/cmd/cleanup
echo "✓ Build complete"
echo ""

# Parse arguments
DRY_RUN=""
CLEAR_EXISTING=""
DELETE_FROM_DB=""
SKIP_DEDUP=""
BATCH_SIZE="100"
WORKERS="10"
TABLE="raw"

while [[ $# -gt 0 ]]; do
    case $1 in
        --dry-run)
            DRY_RUN="--dry-run"
            shift
            ;;
        --clear-existing)
            CLEAR_EXISTING="--clear-existing"
            shift
            ;;
        --delete-from-db)
            DELETE_FROM_DB="--delete-from-db"
            shift
            ;;
        --skip-dedup)
            SKIP_DEDUP="--skip-dedup"
            shift
            ;;
        --batch-size)
            BATCH_SIZE="$2"
            shift 2
            ;;
        --workers)
            WORKERS="$2"
            shift 2
            ;;
        --table)
            TABLE="$2"
            shift 2
            ;;
        --help|-h)
            # Already handled above
            shift
            ;;
        *)
            echo "Unknown option: $1"
            echo "Use --help for usage information"
            exit 1
            ;;
    esac
done

# Display configuration
echo "Configuration:"
echo "  Redis: ${REDIS_URL:-redis://localhost:6379}"
echo "  ClickHouse: $CLICKHOUSE_DSN"
echo "  Table: $TABLE"
echo "  Batch Size: $BATCH_SIZE"
echo "  Workers: $WORKERS"
if [ -n "$SKIP_DEDUP" ]; then
    echo "  Deduplication: DISABLED"
fi
if [ -n "$DRY_RUN" ]; then
    echo "  Mode: DRY RUN (no changes)"
else
    echo "  Mode: LIVE (changes will be made)"
fi
if [ -n "$DELETE_FROM_DB" ]; then
    echo "  ⚠️  DELETE MODE: ENABLED - Will delete from database!"
fi
echo ""

# Confirmation for live runs
if [ -z "$DRY_RUN" ]; then
    echo "⚠️  WARNING: This will modify your database and Redis data!"
    if [ -n "$DELETE_FROM_DB" ]; then
        echo "⚠️  DELETION ENABLED: Filtered content will be PERMANENTLY REMOVED from ClickHouse!"
    fi
    echo ""
    read -p "Are you sure you want to continue? (yes/no): " confirm
    if [ "$confirm" != "yes" ]; then
        echo "Aborted."
        exit 0
    fi
fi

# Run the cleanup tool
echo "🚀 Starting cleanup..."
echo ""
./bin/cleanup --table="$TABLE" --batch-size="$BATCH_SIZE" --workers="$WORKERS" $DRY_RUN $CLEAR_EXISTING $DELETE_FROM_DB $SKIP_DEDUP

echo ""
echo "✓ Script completed"
