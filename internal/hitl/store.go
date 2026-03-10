package hitl

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
)

type Store struct {
	conn clickhouse.Conn
}

func NewStore(dsn string) (*Store, error) {
	conn, err := rawstore.OpenConn(dsn)
	if err != nil {
		return nil, fmt.Errorf("hitl store: %w", err)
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
			extracted_at DateTime,
			chunk_index UInt16,
			reviewed_at DateTime,
			analyst_id String,
			label String,
			verified_title String,
			verified_item_type String,
			verified_vendor String,
			verified_price String,
			verified_description String,
			note String
		) ENGINE = ReplacingMergeTree(reviewed_at)
		ORDER BY (url, extracted_at, chunk_index)
	`, tableName)

	return s.conn.Exec(ctx, query)
}

func (s *Store) ListReviewItems(ctx context.Context, llmTable, screenshotTable, reviewTable string, opt ListOptions) ([]ReviewListItem, error) {
	if opt.Limit <= 0 {
		opt.Limit = 500
	}
	if opt.Limit > 5000 {
		opt.Limit = 5000
	}
	if opt.Offset < 0 {
		opt.Offset = 0
	}
	if opt.Status == "" {
		opt.Status = "unreviewed"
	}

	conds := []string{}
	args := []interface{}{}

	if len(opt.ItemTypes) > 0 {
		clean := make([]string, 0, len(opt.ItemTypes))
		for _, it := range opt.ItemTypes {
			it = strings.TrimSpace(it)
			if it == "" {
				continue
			}
			clean = append(clean, it)
		}
		if len(clean) > 0 {
			conds = append(conds, "le.item_type IN (?)")
			args = append(args, clean)
		}
	}

	if strings.TrimSpace(opt.Search) != "" {
		search := "%" + strings.TrimSpace(opt.Search) + "%"
		conds = append(conds, "(le.url ILIKE ? OR le.vendor ILIKE ? OR le.title ILIKE ?)")
		args = append(args, search, search, search)
	}

	if opt.Status == "reviewed" {
		conds = append(conds, "r.reviewed_at_max > toDateTime(0)")
	} else if opt.Status == "unreviewed" {
		conds = append(conds, "r.reviewed_at_max = toDateTime(0)")
	}

	whereClause := ""
	if len(conds) > 0 {
		whereClause = "WHERE " + strings.Join(conds, " AND ")
	}

	// Drive from screenshots so all successful captures appear for review,
	// even if there is no matching llm_extracted row yet.
	query := fmt.Sprintf(`
		SELECT
			sc.url AS url,
			ifNull(le.le_extracted_at, toDateTime(0)) AS extracted_at,
			ifNull(le.chunk_index, toUInt16(0)) AS chunk_index,
			ifNull(le.item_type, '') AS item_type,
			ifNull(le.title, '') AS title,
			ifNull(le.vendor, '') AS vendor,
			ifNull(le.price, '') AS price,
			ifNull(le.description, '') AS description,
			ifNull(le.confidence, toUInt8(0)) AS confidence,
			sc.screenshot_at AS screenshot_at,
			sc.screenshot_bytes AS screenshot_bytes,
			ifNull(r.reviewed_at_max, toDateTime(0)) AS reviewed_at,
			ifNull(r.analyst_id, '') AS analyst_id,
			ifNull(r.label, '') AS label,
			ifNull(r.verified_title, '') AS verified_title,
			ifNull(r.verified_item_type, '') AS verified_item_type,
			ifNull(r.verified_vendor, '') AS verified_vendor,
			ifNull(r.verified_price, '') AS verified_price,
			ifNull(r.verified_description, '') AS verified_description,
			ifNull(r.note, '') AS note
		FROM (
			SELECT
				url,
				max(captured_at) AS screenshot_at,
				argMax(file_size_bytes, captured_at) AS screenshot_bytes
			FROM %s
			WHERE capture_error = '' AND file_size_bytes > 0
			GROUP BY url
		) AS sc
		LEFT JOIN (
			SELECT
				url,
				max(extracted_at)           AS le_extracted_at,
				argMax(chunk_index,  extracted_at) AS chunk_index,
				argMax(item_type,    extracted_at) AS item_type,
				argMax(title,        extracted_at) AS title,
				argMax(vendor,       extracted_at) AS vendor,
				argMax(price,        extracted_at) AS price,
				argMax(description,  extracted_at) AS description,
				max(confidence)             AS confidence
			FROM %s
			GROUP BY url
		) AS le ON sc.url = le.url
		LEFT JOIN (
			SELECT
				url,
				extracted_at,
				chunk_index,
				max(reviewed_at) AS reviewed_at_max,
				argMax(analyst_id, reviewed_at) AS analyst_id,
				argMax(label, reviewed_at) AS label,
				argMax(verified_title, reviewed_at) AS verified_title,
				argMax(verified_item_type, reviewed_at) AS verified_item_type,
				argMax(verified_vendor, reviewed_at) AS verified_vendor,
				argMax(verified_price, reviewed_at) AS verified_price,
				argMax(verified_description, reviewed_at) AS verified_description,
				argMax(note, reviewed_at) AS note
			FROM %s
			GROUP BY url, extracted_at, chunk_index
		) AS r ON sc.url = r.url
			AND ifNull(le.le_extracted_at, toDateTime(0)) = r.extracted_at
			AND ifNull(le.chunk_index, toUInt16(0)) = r.chunk_index
		%s
		ORDER BY sc.screenshot_at DESC, sc.url ASC
		LIMIT ? OFFSET ?
	`, screenshotTable, llmTable, reviewTable, whereClause)

	args = append(args, opt.Limit, opt.Offset)

	var rows []ReviewListItem
	if err := s.conn.Select(ctx, &rows, query, args...); err != nil {
		return nil, fmt.Errorf("list review items: %w", err)
	}
	return rows, nil
}

func (s *Store) UpsertReview(ctx context.Context, tableName string, in ReviewUpsertRequest) error {
	batch, err := s.conn.PrepareBatch(ctx, fmt.Sprintf(`
		INSERT INTO %s (
			url, extracted_at, chunk_index, reviewed_at, analyst_id, label,
			verified_title, verified_item_type, verified_vendor, verified_price,
			verified_description, note
		)
	`, tableName))
	if err != nil {
		return fmt.Errorf("prepare upsert batch: %w", err)
	}

	now := time.Now().UTC()
	if err := batch.Append(
		in.URL,
		in.ExtractedAt,
		in.ChunkIndex,
		now,
		in.AnalystID,
		in.Label,
		in.VerifiedTitle,
		in.VerifiedItemType,
		in.VerifiedVendor,
		in.VerifiedPrice,
		in.VerifiedDesc,
		in.Note,
	); err != nil {
		return fmt.Errorf("append upsert: %w", err)
	}

	if err := batch.Send(); err != nil {
		return fmt.Errorf("send upsert batch: %w", err)
	}
	return nil
}

// TableCounts holds row counts for all pipeline tables.
type TableCounts struct {
	Raw          uint64 `json:"raw"`
	HardIOCs     uint64 `json:"hard_iocs"`
	LLMExtracted uint64 `json:"llm_extracted"`
	Screenshots  uint64 `json:"screenshots"`
	HITLReviews  uint64 `json:"hitl_reviews"`
}

func (s *Store) GetTableCounts(ctx context.Context) (*TableCounts, error) {
	q := `
		SELECT
			countIf(tbl = 'raw')          AS raw,
			countIf(tbl = 'hard_iocs')    AS hard_iocs,
			countIf(tbl = 'llm_extracted') AS llm_extracted,
			countIf(tbl = 'screenshots')  AS screenshots,
			countIf(tbl = 'hitl_reviews') AS hitl_reviews
		FROM (
			SELECT 'raw' AS tbl FROM raw
			UNION ALL SELECT 'hard_iocs' FROM hard_iocs
			UNION ALL SELECT 'llm_extracted' FROM llm_extracted
			UNION ALL SELECT 'screenshots' FROM screenshots
			UNION ALL SELECT 'hitl_reviews' FROM hitl_reviews
		)
	`
	var row struct {
		Raw          uint64 `ch:"raw"`
		HardIOCs     uint64 `ch:"hard_iocs"`
		LLMExtracted uint64 `ch:"llm_extracted"`
		Screenshots  uint64 `ch:"screenshots"`
		HITLReviews  uint64 `ch:"hitl_reviews"`
	}
	if err := s.conn.QueryRow(ctx, q).Scan(
		&row.Raw, &row.HardIOCs, &row.LLMExtracted, &row.Screenshots, &row.HITLReviews,
	); err != nil {
		return nil, fmt.Errorf("table counts: %w", err)
	}
	return &TableCounts{
		Raw:          row.Raw,
		HardIOCs:     row.HardIOCs,
		LLMExtracted: row.LLMExtracted,
		Screenshots:  row.Screenshots,
		HITLReviews:  row.HITLReviews,
	}, nil
}

func (s *Store) GetLatestScreenshot(ctx context.Context, screenshotTable, targetURL string) ([]byte, string, error) {
	query := fmt.Sprintf(`
		SELECT image_blob, format
		FROM %s
		WHERE url = ? AND capture_error = '' AND file_size_bytes > 0
		ORDER BY captured_at DESC
		LIMIT 1
	`, screenshotTable)

	var blob string
	var format string
	if err := s.conn.QueryRow(ctx, query, targetURL).Scan(&blob, &format); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no rows") {
			return nil, "", nil
		}
		return nil, "", fmt.Errorf("query screenshot blob: %w", err)
	}
	return []byte(blob), format, nil
}
