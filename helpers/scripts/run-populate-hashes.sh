#!/bin/bash

# Content Hash Population Script
# Populates the content_hash column in the database with simhash values

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
cd "$REPO_ROOT"

echo "==================================================================="
echo "  Content Hash Population Tool"
echo "==================================================================="
echo ""

# Parse arguments first to handle --help
for arg in "$@"; do
    if [ "$arg" = "--help" ] || [ "$arg" = "-h" ]; then
        echo "Usage: $0 [OPTIONS]"
        echo ""
        echo "Populates content_hash column with simhash values for deduplication."
        echo ""
        echo "Options:"
        echo "  --dry-run           Run in dry-run mode (no changes made)"
        echo "  --force             Force update even if content_hash already exists"
        echo "  --batch-size N      Process N records per batch (default: 1000)"
        echo "  --workers N         Number of parallel workers (default: 10)"
        echo "  --table NAME        ClickHouse table to process (default: raw)"
        echo "  --help, -h          Show this help message"
        echo ""
        echo "Environment variables:"
        echo "  CLICKHOUSE_DSN      Required - ClickHouse connection string"
        echo ""
        echo "Examples:"
        echo "  $0 --dry-run                        # Preview what would be updated"
        echo "  $0                                  # Populate empty content_hash fields"
        echo "  $0 --force                          # Re-populate all content_hash fields"
        echo "  $0 --workers 20                     # Use 20 parallel workers"
        echo "  $0 --table hard_iocs                # Process hard_iocs table"
        exit 0
    fi
done

# Check if CLICKHOUSE_DSN is set
if [ -z "$CLICKHOUSE_DSN" ]; then
    echo "❌ Error: CLICKHOUSE_DSN environment variable is not set"
    echo "Please set it like: export CLICKHOUSE_DSN='tcp://...:9000?username=...'"
    exit 1
fi

# Build the tool
echo "📦 Building populate-hashes tool..."
mkdir -p bin
go build -o bin/populate-hashes ./helpers/cmd/populate-hashes
echo "✓ Build complete"
echo ""

# Parse arguments
DRY_RUN=""
FORCE=""
BATCH_SIZE="1000"
WORKERS="10"
TABLE="raw"

while [[ $# -gt 0 ]]; do
    case $1 in
        --dry-run)
            DRY_RUN="--dry-run"
            shift
            ;;
        --force)
            FORCE="--force"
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
echo "  ClickHouse: $CLICKHOUSE_DSN"
echo "  Table: $TABLE"
echo "  Batch Size: $BATCH_SIZE"
echo "  Workers: $WORKERS"
if [ -n "$FORCE" ]; then
    echo "  Mode: FORCE UPDATE (re-populate all hashes)"
else
    echo "  Mode: UPDATE EMPTY (only populate empty content_hash fields)"
fi
if [ -n "$DRY_RUN" ]; then
    echo "  Dry Run: YES (no changes)"
fi
echo ""

# Confirmation for live runs
if [ -z "$DRY_RUN" ]; then
    if [ -n "$FORCE" ]; then
        echo "⚠️  WARNING: This will re-compute and update ALL content hashes!"
    else
        echo "ℹ️  This will populate empty content_hash fields in the database."
    fi
    echo ""
    read -p "Continue? (yes/no): " confirm
    if [ "$confirm" != "yes" ]; then
        echo "Aborted."
        exit 0
    fi
fi

# Run the tool
echo "🚀 Starting hash population..."
echo ""
./bin/populate-hashes --table="$TABLE" --batch-size="$BATCH_SIZE" --workers="$WORKERS" $DRY_RUN $FORCE

echo ""
echo "✓ Script completed"
