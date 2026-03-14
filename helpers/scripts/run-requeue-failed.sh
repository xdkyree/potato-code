#!/bin/bash
# Requeue URLs that failed LLM analysis due to transient errors (e.g., timeouts)
# Only re-adds URLs that:
#   1. Were queued for LLM (in set:llm_queued)
#   2. Have NO results in llm_extracted table (analysis failed)
#   3. Are NOT in set:llm_processed (not explicitly rejected)
# This ensures we retry timeout failures without re-processing rejected content.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
cd "$REPO_ROOT"

# Load environment variables from .env file if not already set
if [ -f .env ]; then
    echo "Loading environment from .env file..."
    # Only export if not already set
    if [ -z "${CLICKHOUSE_DSN:-}" ]; then
        export CLICKHOUSE_DSN=$(grep '^CLICKHOUSE_DSN=' .env | cut -d'=' -f2-)
    fi
    if [ -z "${REDIS_URL:-}" ]; then
        export REDIS_URL=$(grep '^REDIS_URL=' .env | cut -d'=' -f2- || echo "redis://localhost:6379")
    fi
else
    echo "Warning: .env file not found"
    echo "Please ensure CLICKHOUSE_DSN and REDIS_URL are set"
fi

# Compile the utility
echo "Building requeue-failed utility..."
go build -o requeue-failed ./helpers/cmd/requeue-failed

# Run with arguments
./requeue-failed "$@"

# Cleanup binary
rm -f requeue-failed

echo "Done."
