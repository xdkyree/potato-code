package translator

import (
    "context"
    "time"

    "github.com/kyree/darkweb-intel-pipeline/internal/rawstore"
)

// InsertTranslations inserts a batch of PostTranslationRow into the specified ClickHouse table.
func InsertTranslations(ctx context.Context, store *rawstore.ClickHouseStore, table string, rows []PostTranslationRow) error {
    // Ensure translated_at is set
    now := time.Now()
    for i := range rows {
        if rows[i].TranslatedAt.IsZero() {
            rows[i].TranslatedAt = now
        }
    }

    return store.InsertBatch(ctx, table, rows)
}
