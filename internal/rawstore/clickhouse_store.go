package rawstore

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

type ClickHouseStore struct {
	conn clickhouse.Conn
}

func NewClickHouseStore(dsn string) (*ClickHouseStore, error) {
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

// Query returns rows for manual iteration.
func (s *ClickHouseStore) Query(ctx context.Context, query string, args ...interface{}) (interface{}, error) {
	rows, err := s.conn.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query: %w", err)
	}
	return rows, nil
}

// GetByURL fetches the markdown body (with HTML fallback) for a specific URL from the raw table
func (s *ClickHouseStore) GetByURL(ctx context.Context, tableName, url string) (string, error) {
	query := fmt.Sprintf("SELECT markdown_body, html_body FROM %s WHERE url = ? ORDER BY scraped_at DESC LIMIT 1", tableName)

	var markdownBody, htmlBody string
	row := s.conn.QueryRow(ctx, query, url)
	if err := row.Scan(&markdownBody, &htmlBody); err != nil {
		return "", fmt.Errorf("failed to fetch URL %s: %w", url, err)
	}

	// Prefer markdown, fallback to HTML
	if markdownBody != "" {
		return markdownBody, nil
	}
	return htmlBody, nil
}

// EnsureDatabase creates the database if it doesn't exist
func (s *ClickHouseStore) EnsureDatabase(ctx context.Context, dbName string) error {
	query := fmt.Sprintf("CREATE DATABASE IF NOT EXISTS %s", dbName)

	if err := s.conn.Exec(ctx, query); err != nil {
		return fmt.Errorf("failed to create database %s: %w", dbName, err)
	}

	return nil
}

// EnsureTable creates the raw table if it doesn't exist
func (s *ClickHouseStore) EnsureTable(ctx context.Context, tableName string) error {
	query := fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s (
			url String,
			scraped_at DateTime,
			http_status UInt16,
			html_body String CODEC(ZSTD(1)),
			markdown_body String CODEC(ZSTD(1))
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

	return nil
}
