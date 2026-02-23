package rawstore

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

type ClickHouseStore struct {
	conn clickhouse.Conn
}

// OpenConn opens a ClickHouse connection with production-grade settings
// (timeouts, connection pooling, LZ4 compression) and verifies connectivity
// via Ping. Use this wherever a ClickHouse connection is needed so that
// all services share the same configuration.
func OpenConn(dsn string) (clickhouse.Conn, error) {
	opts, err := clickhouse.ParseDSN(dsn)
	if err != nil {
		return nil, fmt.Errorf("invalid clickhouse dsn: %w", err)
	}

	// Set generous timeouts for remote ClickHouse connections
	// This is critical for slow/remote servers
	opts.DialTimeout = 60 * time.Second
	opts.ConnMaxLifetime = 300 * time.Second
	opts.MaxOpenConns = 10
	opts.MaxIdleConns = 5

	// Enable compression for network transfer (critical for remote servers!)
	// This can reduce data transfer by 10-100x for HTML content
	// Only set if not already configured via DSN
	if opts.Compression == nil {
		opts.Compression = &clickhouse.Compression{
			Method: clickhouse.CompressionLZ4,
		}
	}

	conn, err := clickhouse.Open(opts)
	if err != nil {
		return nil, fmt.Errorf("failed to open clickhouse connection: %w", err)
	}

	ctx := clickhouse.Context(context.Background(), clickhouse.WithSettings(map[string]interface{}{
		"max_execution_time": 300,
	}))
	if err := conn.Ping(ctx); err != nil {
		return nil, fmt.Errorf("failed to ping clickhouse: %w", err)
	}

	return conn, nil
}

func NewClickHouseStore(dsn string) (*ClickHouseStore, error) {
	conn, err := OpenConn(dsn)
	if err != nil {
		return nil, err
	}
	return &ClickHouseStore{conn: conn}, nil
}

func (s *ClickHouseStore) Close() error {
	return s.conn.Close()
}

// GetConn returns the underlying ClickHouse connection
func (s *ClickHouseStore) GetConn() driver.Conn {
	return s.conn
}

func (s *ClickHouseStore) InsertBatch(ctx context.Context, tableName string, data interface{}) error {
	// 1. Validate that input is a slice
	val := reflect.ValueOf(data)
	if val.Kind() != reflect.Slice {
		return fmt.Errorf("data must be a slice, got %T", data)
	}

	// Return early if slice is empty to avoid unnecessary network calls
	if val.Len() == 0 {
		return nil
	}

	// Add ClickHouse-specific settings to context for longer execution time
	ctx = clickhouse.Context(ctx, clickhouse.WithSettings(map[string]interface{}{
		"max_execution_time": 300,
	}))

	// 2. Prepare the batch
	// "INSERT INTO table" allows AppendStruct to match fields automatically via `ch` tags
	batch, err := s.conn.PrepareBatch(ctx, fmt.Sprintf("INSERT INTO %s", tableName))
	if err != nil {
		return fmt.Errorf("failed to prepare batch for %s: %w", tableName, err)
	}

	// 3. Iterate over the slice and append to batch
	for i := 0; i < val.Len(); i++ {
		// Obtain the element value
		elem := val.Index(i)

		// Ensure we pass a pointer to AppendStruct. Create a new pointer and set its value.
		ptr := reflect.New(elem.Type())
		ptr.Elem().Set(elem)

		if err := batch.AppendStruct(ptr.Interface()); err != nil {
			return fmt.Errorf("failed to append struct at index %d: %w", i, err)
		}
	}

	// 4. Send the batch
	if err := batch.Send(); err != nil {
		return fmt.Errorf("failed to send batch to %s: %w", tableName, err)
	}

	return nil
}

// Exec allows running generic queries like TRUNCATE, OPTIMIZE, or ALTER
func (s *ClickHouseStore) Exec(ctx context.Context, query string, args ...interface{}) error {
	return s.conn.Exec(ctx, query, args...)
}

// Select scans all rows matching the query into the destination slice.
func (s *ClickHouseStore) Select(ctx context.Context, dest interface{}, query string, args ...interface{}) error {
	// The driver's Select method automatically handles reflection
	// mapping DB columns to struct fields with `ch` tags.
	if err := s.conn.Select(ctx, dest, query, args...); err != nil {
		return fmt.Errorf("failed to select: %w", err)
	}
	return nil
}

// QueryRow returns a single row for scanning.
func (s *ClickHouseStore) QueryRow(ctx context.Context, query string, args ...interface{}) driver.Row {
	return s.conn.QueryRow(ctx, query, args...)
}

// GetByURL fetches the markdown body (with HTML fallback) for a specific URL from the raw table
func (s *ClickHouseStore) GetByURL(ctx context.Context, tableName, url string) (string, error) {
	// Strip URL fragment — fragments are client-side anchors and are never stored in the DB
	if idx := strings.IndexByte(url, '#'); idx != -1 {
		url = url[:idx]
	}

	query := fmt.Sprintf("SELECT markdown_body, html_body FROM %s WHERE url = ? ORDER BY scraped_at DESC LIMIT 1", tableName)

	var markdownBody, htmlBody string
	row := s.conn.QueryRow(ctx, query, url)
	if err := row.Scan(&markdownBody, &htmlBody); err != nil {
		// "no rows in result set" means the URL was never stored (e.g. stale Redis queue
		// entry from a previous session after DB truncation). Treat it as empty content
		// so callers can log a clean warning rather than a misleading error.
		if strings.Contains(err.Error(), "no rows in result set") {
			return "", nil
		}
		return "", fmt.Errorf("failed to fetch URL %s: %w", url, err)
	}

	// Prefer markdown, fallback to HTML
	if markdownBody != "" {
		return markdownBody, nil
	}
	return htmlBody, nil
}

// GetAllURLs fetches all unique URLs from the specified table
func (s *ClickHouseStore) GetAllURLs(ctx context.Context, tableName string) ([]string, error) {
	query := fmt.Sprintf("SELECT DISTINCT url FROM %s ORDER BY url", tableName)

	var urls []string
	rows, err := s.conn.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query URLs from %s: %w", tableName, err)
	}
	defer rows.Close()

	for rows.Next() {
		var url string
		if err := rows.Scan(&url); err != nil {
			return nil, fmt.Errorf("failed to scan URL: %w", err)
		}
		urls = append(urls, url)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating URLs: %w", err)
	}

	return urls, nil
}

// EnsureTable creates the raw table if it doesn't exist
func (s *ClickHouseStore) EnsureTable(ctx context.Context, tableName string) error {
	query := fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s (
			url String,
			scraped_at DateTime,
			http_status UInt16,
			html_body String CODEC(ZSTD(1)),
			markdown_body String CODEC(ZSTD(1)),
			content_hash String DEFAULT ''
		) ENGINE = MergeTree
		ORDER BY (scraped_at, url)
		SETTINGS index_granularity = 8192
	`, tableName)

	if err := s.conn.Exec(ctx, query); err != nil {
		return fmt.Errorf("failed to create table %s: %w", tableName, err)
	}

	// Attempt to add markdown_body column if it doesn't exist (for existing tables)
	alterQuery := fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS markdown_body String CODEC(ZSTD(1))`, tableName)
	_ = s.conn.Exec(ctx, alterQuery) // Ignore error if column already exists

	// Attempt to add content_hash column if it doesn't exist (for existing tables)
	alterHashQuery := fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS content_hash String DEFAULT ''`, tableName)
	_ = s.conn.Exec(ctx, alterHashQuery) // Ignore error if column already exists

	return nil
}
