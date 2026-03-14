#!/bin/bash

# Telegram IOC Cleanup Migration
# Re-applies the current Telegram handle filtering rules to every row in
# hard_iocs and patches rows whose telegram column changes.

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
cd "$REPO_ROOT"

echo "==================================================================="
echo "  Telegram IOC Cleanup Migration"
echo "==================================================================="
echo ""

for arg in "$@"; do
    if [ "$arg" = "--help" ] || [ "$arg" = "-h" ]; then
        echo "Usage: $0 [OPTIONS]"
        echo ""
        echo "Options:"
        echo "  --dry-run           Report changes without writing to the database"
        echo "  --batch-size N      Flush N ALTER TABLE UPDATE mutations at once (default: 500)"
        echo "  --workers N         Parallel filter workers (default: 8)"
        echo "  --help, -h          Show this help message"
        echo ""
        echo "Environment variables:"
        echo "  CLICKHOUSE_DSN      Required - ClickHouse connection string"
        echo ""
        echo "Examples:"
        echo "  $0 --dry-run                   # Preview which rows would be patched"
        echo "  $0                             # Apply patches"
        echo "  $0 --batch-size 200 --workers 4"
        exit 0
    fi
done

if [ -z "$CLICKHOUSE_DSN" ]; then
    echo "❌ Error: CLICKHOUSE_DSN environment variable is not set"
    echo "Please set it like: export CLICKHOUSE_DSN='tcp://...:9000?username=...'"
    exit 1
fi

echo "Building migration tool..."
go build -o /tmp/clean-telegram-iocs ./helpers/cmd/clean-telegram-iocs/
echo "✓ Build complete"
echo ""

CLICKHOUSE_DSN="$CLICKHOUSE_DSN" /tmp/clean-telegram-iocs "$@"
