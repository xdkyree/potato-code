set -euo pipefail
rm -f last_screenshot.jpg

DSN="${CLICKHOUSE_DSN:-}"
if [ -z "$DSN" ]; then
  echo "CLICKHOUSE_DSN is required"
  exit 1
fi

CH_USER="$(printf '%s' "$DSN" | sed -E 's#^clickhouse://([^:]+):.*#\1#')"
CH_PASS="$(printf '%s' "$DSN" | sed -E 's#^clickhouse://[^:]+:([^@]+)@.*#\1#')"
CH_HOST="$(printf '%s' "$DSN" | sed -E 's#^clickhouse://[^@]+@([^:/?]+).*#\1#')"
CH_PORT="$(printf '%s' "$DSN" | sed -nE 's#^clickhouse://[^@]+@[^:/?]+:([0-9]+).*$#\1#p')"
CH_DB="$(printf '%s' "$DSN" | sed -nE 's#.*[?&]database=([^&]+).*#\1#p')"

clickhouse-client \
  --host "$CH_HOST" \
  --port "${CH_PORT:-9000}" \
  --user "$CH_USER" \
  --password "$CH_PASS" \
  --database "${CH_DB:-default}" \
  -q "SELECT base64Encode(image_blob) FROM screenshots WHERE capture_error = '' AND file_size_bytes > 0 ORDER BY captured_at DESC LIMIT 1 FORMAT TabSeparatedRaw" \
| base64 -d > last_screenshot.jpg