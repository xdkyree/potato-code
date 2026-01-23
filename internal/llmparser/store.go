package llmparser

import (
	"context"
	"fmt"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// Store handles ClickHouse operations for LLM extracted data
type Store struct {
	conn clickhouse.Conn
}

// NewStore creates a new ClickHouse store
func NewStore(dsn string) (*Store, error) {
	opts, err := clickhouse.ParseDSN(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse DSN: %w", err)
	}

	conn, err := clickhouse.Open(opts)
	if err != nil {
		return nil, fmt.Errorf("connect to ClickHouse: %w", err)
	}

	if err := conn.Ping(context.Background()); err != nil {
		return nil, fmt.Errorf("ping ClickHouse: %w", err)
	}

	return &Store{conn: conn}, nil
}

// Close closes the ClickHouse connection
func (s *Store) Close() error {
	return s.conn.Close()
}

// EnsureTable creates the table if it doesn't exist
func (s *Store) EnsureTable(ctx context.Context, tableName string) error {
	query := fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s (
			url String,
			extracted_at DateTime,
			thread_title String,
			author String,
			contacts Array(String),
			pricing String,
			content String,
			threat_level String,
			tags Array(String)
		) ENGINE = MergeTree()
		ORDER BY extracted_at
	`, tableName)

	if err := s.conn.Exec(ctx, query); err != nil {
		return err
	}

	// Try to add tags column if it doesn't exist (for existing tables)
	alterQuery := fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS tags Array(String)`, tableName)
	_ = s.conn.Exec(ctx, alterQuery) // Ignore error if column exists

	return nil
}

// Insert inserts a single extracted record
func (s *Store) Insert(ctx context.Context, tableName string, data *LLMExtracted) error {
	query := fmt.Sprintf(`
		INSERT INTO %s (url, extracted_at, thread_title, author, contacts, pricing, content, threat_level, tags)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, tableName)

	return s.conn.Exec(ctx, query,
		data.URL,
		data.ExtractedAt,
		data.ThreadTitle,
		data.Author,
		data.Contacts,
		data.Pricing,
		data.Content,
		data.ThreatLevel,
		data.Tags,
	)
}
