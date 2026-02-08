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
			item_type String,
			title String,
			vendor String,
			contacts Array(String),
			price String,
			currency String,
			description String,
			threat_level String,
			service_type Array(String),
			source_chunk String,
			confidence String,
			
			chunk_index UInt16 DEFAULT 0,
			total_chunks UInt16 DEFAULT 1,
			chunk_method String DEFAULT 'unknown',
			ioc_locations_count UInt16 DEFAULT 0
		) ENGINE = MergeTree()
		ORDER BY extracted_at
	`, tableName)

	if err := s.conn.Exec(ctx, query); err != nil {
		return err
	}

	return nil
}

// Insert inserts a single extracted record
func (s *Store) Insert(ctx context.Context, tableName string, data *LLMExtracted) error {
	query := fmt.Sprintf(`
		INSERT INTO %s (url, extracted_at, item_type, title, vendor, contacts, price, currency, description, threat_level, service_type, source_chunk, confidence, chunk_index, total_chunks, chunk_method, ioc_locations_count)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, tableName)

	return s.conn.Exec(ctx, query,
		data.URL,
		data.ExtractedAt,
		data.ItemType,
		data.Title,
		data.Vendor,
		data.Contacts,
		data.Price,
		data.Currency,
		data.Description,
		data.ThreatLevel,
		data.ServiceType,
		data.SourceChunk,
		data.Confidence,
		data.ChunkIndex,
		data.TotalChunks,
		data.ChunkMethod,
		data.IOCLocationsCount,
	)
}

// InsertBatch inserts multiple extracted records in a single batch
func (s *Store) InsertBatch(ctx context.Context, tableName string, data []LLMExtracted) error {
	if len(data) == 0 {
		return nil
	}

	batch, err := s.conn.PrepareBatch(ctx, fmt.Sprintf(`
		INSERT INTO %s (url, extracted_at, item_type, title, vendor, contacts, price, currency, description, threat_level, service_type, source_chunk, confidence, chunk_index, total_chunks, chunk_method, ioc_locations_count)
	`, tableName))
	if err != nil {
		return fmt.Errorf("prepare batch: %w", err)
	}

	for _, item := range data {
		err = batch.Append(
			item.URL,
			item.ExtractedAt,
			item.ItemType,
			item.Title,
			item.Vendor,
			item.Contacts,
			item.Price,
			item.Currency,
			item.Description,
			item.ThreatLevel,
			item.ServiceType,
			item.SourceChunk,
			item.Confidence,
			item.ChunkIndex,
			item.TotalChunks,
			item.ChunkMethod,
			item.IOCLocationsCount,
		)
		if err != nil {
			return fmt.Errorf("append to batch: %w", err)
		}
	}

	return batch.Send()
}
