package screenshot

import (
	"context"
	"fmt"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
)

// Store handles ClickHouse operations for screenshot data.
type Store struct {
	conn clickhouse.Conn
}

func NewStore(dsn string) (*Store, error) {
	conn, err := rawstore.OpenConn(dsn)
	if err != nil {
		return nil, fmt.Errorf("screenshot store: %w", err)
	}
	return &Store{conn: conn}, nil
}

func (s *Store) Close() error {
	return s.conn.Close()
}

func (s *Store) EnsureTable(ctx context.Context, tableName string) error {
	query := fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s (
			url String,
			captured_at DateTime,
			format LowCardinality(String) DEFAULT 'jpeg',
			width UInt32,
			height UInt32,
			file_size_bytes UInt64,
			image_blob String CODEC(ZSTD(3)),
			capture_error String DEFAULT '',
			source_extracted_at DateTime DEFAULT now()
		) ENGINE = MergeTree()
		ORDER BY (captured_at, url)
	`, tableName)

	return s.conn.Exec(ctx, query)
}

func (s *Store) InsertBatch(ctx context.Context, tableName string, data []Record) error {
	if len(data) == 0 {
		return nil
	}

	batch, err := s.conn.PrepareBatch(ctx, fmt.Sprintf(`
		INSERT INTO %s (url, captured_at, format, width, height, file_size_bytes, image_blob, capture_error, source_extracted_at)
	`, tableName))
	if err != nil {
		return fmt.Errorf("prepare batch: %w", err)
	}

	for _, item := range data {
		err = batch.Append(
			item.URL,
			item.CapturedAt,
			item.Format,
			item.Width,
			item.Height,
			item.FileSizeBytes,
			item.ImageBlob,
			item.CaptureError,
			item.SourceExtractedAt,
		)
		if err != nil {
			return fmt.Errorf("append to batch: %w", err)
		}
	}

	return batch.Send()
}

// EnqueueBackfillCandidates returns URLs present in llm_extracted but missing in screenshot table.
func (s *Store) EnqueueBackfillCandidates(ctx context.Context, llmTable, screenshotTable string, limit int) ([]Job, error) {
	query := fmt.Sprintf(`
		SELECT url, max(extracted_at) AS extracted_at
		FROM %s
		WHERE url NOT IN (SELECT DISTINCT url FROM %s)
		GROUP BY url
		ORDER BY extracted_at DESC
		LIMIT ?
	`, llmTable, screenshotTable)

	rows, err := s.conn.Query(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("query backfill candidates: %w", err)
	}
	defer rows.Close()

	jobs := make([]Job, 0, limit)
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.URL, &j.SourceExtractedAt); err != nil {
			return nil, fmt.Errorf("scan backfill candidate: %w", err)
		}
		jobs = append(jobs, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate backfill candidates: %w", err)
	}

	return jobs, nil
}

func (s *Store) HasScreenshotForURL(ctx context.Context, tableName, targetURL string) (bool, error) {
	query := fmt.Sprintf("SELECT count() FROM %s WHERE url = ?", tableName)
	var cnt uint64
	if err := s.conn.QueryRow(ctx, query, targetURL).Scan(&cnt); err != nil {
		return false, fmt.Errorf("query screenshot by url: %w", err)
	}
	return cnt > 0, nil
}

func zeroTime(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC()
	}
	return t.UTC()
}
