#!/bin/bash

# Redis maintenance helper for pipeline queue metadata.
# Default mode is dry-run (no changes).

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
cd "$REPO_ROOT"

APPLY=false
BACKUP=false

usage() {
  cat <<'EOF'
Usage: helpers/scripts/run-redis-maintenance.sh [OPTIONS]

Options:
  --apply         Apply cleanup (default is dry-run)
  --backup        Create Redis RDB snapshot backup before cleanup
  --help, -h      Show this help

What this script does:
  1) Inspects retry queues and their :attempts hashes.
  2) Finds stale retry-attempt hashes where retry queue depth is 0.
  3) In --apply mode, deletes only those stale :attempts hashes.

Notes:
  - This script does NOT clear set:llm_queued or other dedup sets.
  - It is intentionally conservative and targets stale retry metadata only.
EOF
}

for arg in "$@"; do
  case "$arg" in
    --apply)
      APPLY=true
      ;;
    --backup)
      BACKUP=true
      ;;
    --help|-h)
      usage
      exit 0
      ;;
    *)
      echo "Unknown option: $arg"
      usage
      exit 1
      ;;
  esac
done

if ! docker compose ps redis >/dev/null 2>&1; then
  echo "❌ Could not access docker compose redis service"
  exit 1
fi

redis_cli() {
  docker compose exec -T redis redis-cli "$@"
}

exists() {
  redis_cli EXISTS "$1" | tr -d '\r'
}

zcard() {
  redis_cli ZCARD "$1" | tr -d '\r'
}

hcard() {
  redis_cli HLEN "$1" | tr -d '\r'
}

echo "==================================================================="
echo "  Redis Retry Metadata Maintenance"
echo "==================================================================="
if $APPLY; then
  echo "Mode: APPLY"
else
  echo "Mode: DRY RUN"
fi

echo

if $BACKUP; then
  ts="$(date +%Y%m%d-%H%M%S)"
  out_dir="backups/redis"
  out_file="$out_dir/dump-${ts}.rdb"
  mkdir -p "$out_dir"

  echo "📦 Creating Redis snapshot backup..."
  redis_cli BGSAVE >/dev/null

  # Wait up to ~60s for background save to finish.
  for _ in $(seq 1 60); do
    in_progress="$(redis_cli INFO persistence | awk -F: '/rdb_bgsave_in_progress/ {print $2}' | tr -d '\r')"
    if [ "$in_progress" = "0" ]; then
      break
    fi
    sleep 1
  done

  docker cp redis:/data/dump.rdb "$out_file"
  echo "✓ Backup saved to $out_file"
  echo
fi

retry_stages=("urls_to_crawl" "files_to_extract" "raw_to_llm" "llm_to_screenshot")

declare -a stale_hashes

echo "Stage check results:"
printf "%-22s %-28s %-12s %-12s\n" "stage" "retry_queue_key" "queue_depth" "attempts"
for stage in "${retry_stages[@]}"; do
  zkey="retry:${stage}"
  hkey="${zkey}:attempts"

  zdepth=0
  hattempts=0

  if [ "$(exists "$zkey")" = "1" ]; then
    zdepth="$(zcard "$zkey")"
  fi

  if [ "$(exists "$hkey")" = "1" ]; then
    hattempts="$(hcard "$hkey")"
  fi

  printf "%-22s %-28s %-12s %-12s\n" "$stage" "$zkey" "$zdepth" "$hattempts"

  if [ "$hattempts" -gt 0 ] && [ "$zdepth" -eq 0 ]; then
    stale_hashes+=("$hkey")
  fi
done

echo
if [ "${#stale_hashes[@]}" -eq 0 ]; then
  echo "✓ No stale retry-attempt hashes found"
  exit 0
fi

echo "Found stale retry-attempt hash keys (attempts > 0 while queue depth = 0):"
for k in "${stale_hashes[@]}"; do
  c="$(hcard "$k")"
  echo "  - $k (entries: $c)"
done

echo
if ! $APPLY; then
  echo "Dry-run only. Re-run with --apply to delete these stale hash keys."
  exit 0
fi

echo "Applying cleanup..."
for k in "${stale_hashes[@]}"; do
  deleted="$(redis_cli DEL "$k" | tr -d '\r')"
  echo "  - DEL $k => $deleted"
done

echo
 echo "✓ Cleanup complete"
