package cache

import (
	"context"
	"database/sql"
)

const ftsReadinessSchemaVersion = 23

const createFTSIndex = `CREATE VIRTUAL TABLE IF NOT EXISTS fts_index USING fts5(repo_id UNINDEXED, source_id UNINDEXED, path UNINDEXED, title, body)`

// Compare the two sets once, not one scan of UNINDEXED FTS columns per source.
// The migration uses this only to detect missing membership, not to rebuild.
const legacyFTSMissingKeys = `SELECT repo_id, id FROM sources
EXCEPT
SELECT repo_id, source_id FROM fts_index`

func applyFTSReadinessMigration(ctx context.Context, tx *sql.Tx, ftsAvailable bool) error {
	if err := execTx(ctx, tx, `CREATE TABLE IF NOT EXISTS fts_projection_dirty (
		repo_id TEXT PRIMARY KEY NOT NULL REFERENCES repos(repo_id) ON DELETE CASCADE
	) WITHOUT ROWID`); err != nil {
		return err
	}
	if !ftsAvailable {
		return execTx(ctx, tx, `INSERT OR IGNORE INTO fts_projection_dirty SELECT DISTINCT repo_id FROM sources`)
	}
	if err := execTx(ctx, tx, createFTSIndex); err != nil {
		return err
	}
	return execTx(ctx, tx, `INSERT OR IGNORE INTO fts_projection_dirty
SELECT DISTINCT repo_id FROM (`+legacyFTSMissingKeys+`)`)
}

func ftsTableExists(ctx context.Context, db *sql.DB) (bool, error) {
	var exists bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (
SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'fts_index')`).Scan(&exists)
	return exists, err
}

type ErrFTSProjectionIncomplete struct{}

func (ErrFTSProjectionIncomplete) Error() string {
	return "full-text index is incomplete; ask an operator to run gitcode-mcp index for the selected repository and cache"
}

func (ErrFTSProjectionIncomplete) DiagnosticCode() string { return "fts_projection_incomplete" }

const scopedFTSDirtyQuery = `SELECT EXISTS (SELECT 1 FROM fts_projection_dirty WHERE repo_id = ?)`

func ftsProjectionDirty(ctx context.Context, tx *sql.Tx, repoID string, tracked bool) (bool, error) {
	query := `SELECT EXISTS (SELECT 1 FROM fts_projection_dirty LIMIT 1)`
	var args []any
	switch {
	case !tracked && repoID == "":
		query = `SELECT EXISTS (` + legacyFTSMissingKeys + `)`
	case !tracked:
		query = `SELECT EXISTS (SELECT id FROM sources WHERE repo_id = ?
EXCEPT SELECT source_id FROM fts_index WHERE repo_id = ?)`
		args = []any{repoID, repoID}
	case repoID != "":
		query = scopedFTSDirtyQuery
		args = []any{repoID}
	}
	var dirty bool
	err := tx.QueryRowContext(ctx, query, args...).Scan(&dirty)
	return dirty, err
}

// RepairSearchProjection is only called by explicit index maintenance while
// holding the cache writer lease. Never publish readiness without the index.
func (s *SQLiteStore) RepairSearchProjection(ctx context.Context, repoID string, force bool) error {
	if !s.useFTS || !s.trackFTSReadiness || repoID == "" {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if !force {
		dirty, err := ftsProjectionDirty(ctx, tx, repoID, true)
		if err != nil || !dirty {
			return err
		}
	}
	if err := execTx(ctx, tx, `DELETE FROM fts_index WHERE repo_id = ?`, repoID); err != nil {
		return err
	}
	if err := execTx(ctx, tx, `INSERT INTO fts_index (repo_id, source_id, path, title, body)
SELECT repo_id, id, path, title, body FROM sources WHERE repo_id = ?`, repoID); err != nil {
		return err
	}
	if err := execTx(ctx, tx, `DELETE FROM fts_projection_dirty WHERE repo_id = ?`, repoID); err != nil {
		return err
	}
	return tx.Commit()
}
