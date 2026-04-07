#!/bin/bash

# Remove URLs containing hazmat terms from Redis keys used by the pipeline.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
cd "$REPO_ROOT"

show_help() {
    echo "Usage: $0 [OPTIONS]"
    echo ""
    echo "Options:"
    echo "  --dry-run             Preview changes without deleting"
    echo "  --redis-url URL       Redis URL (default: REDIS_URL env or redis://localhost:6379)"
    echo "  --hazmat-file PATH    Hazmat terms file (default: FILTER_HAZMAT_FILE env or data/hazmat_terms.txt)"
    echo "  --include-crawled-urls Also scan set:crawled_urls (can be very large)"
    echo "  --progress-every N    Log progress every N scanned items (default: 100000)"
    echo "  --help, -h            Show this help"
    echo ""
    echo "Examples:"
    echo "  $0 --dry-run"
    echo "  $0"
    echo "  $0 --redis-url redis://localhost:6379 --hazmat-file data/hazmat_terms.txt"
}

for arg in "$@"; do
    case "$arg" in
        --help|-h)
            show_help
            exit 0
            ;;
    esac
done

# Load FILTER_HAZMAT_FILE from .env only if currently unset.
if [ -f .env ]; then
    if [ -z "${FILTER_HAZMAT_FILE:-}" ]; then
        export FILTER_HAZMAT_FILE="$(grep '^FILTER_HAZMAT_FILE=' .env | cut -d'=' -f2- || true)"
    fi
fi

DRY_RUN=false
for arg in "$@"; do
    if [ "$arg" = "--dry-run" ]; then
        DRY_RUN=true
        break
    fi
done

if [ "$DRY_RUN" = false ]; then
    echo "WARNING: this will remove matching URLs from Redis queues/sets/hashes."
    read -r -p "Type 'yes' to continue: " confirm
    if [ "$confirm" != "yes" ]; then
        echo "Aborted."
        exit 0
    fi
fi

echo "Building clean-hazmat-urls utility..."
mkdir -p bin
go build -o bin/clean-hazmat-urls ./helpers/cmd/clean-hazmat-urls
echo "Build complete"
echo ""

./bin/clean-hazmat-urls "$@"
