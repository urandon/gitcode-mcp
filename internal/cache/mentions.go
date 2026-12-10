package cache

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
)

const (
	mentionProjectionSchemaVersion = 22
	DefaultMentionBackfillLimit    = 8
	MaxMentionBackfillLimit        = 32
)

func applyMentionProjectionMigration(ctx context.Context, tx *sql.Tx, _ bool) error {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS source_mention_projection (
			repo_id TEXT NOT NULL, source_id TEXT NOT NULL,
			source_revision TEXT NOT NULL, limit_reason TEXT NOT NULL,
			PRIMARY KEY(repo_id, source_id),
			FOREIGN KEY(repo_id, source_id) REFERENCES sources(repo_id, id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS source_mentions (
			repo_id TEXT NOT NULL, source_id TEXT NOT NULL,
			target_kind TEXT NOT NULL CHECK(target_kind IN ('issue', 'pull_request')),
			target_number INTEGER NOT NULL CHECK(target_number > 0),
			PRIMARY KEY(repo_id, source_id, target_kind, target_number),
			FOREIGN KEY(repo_id, source_id) REFERENCES source_mention_projection(repo_id, source_id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_source_mentions_target ON source_mentions(repo_id, target_kind, target_number, source_id)`,
		`CREATE TABLE IF NOT EXISTS source_mention_backfill (
			repo_id TEXT PRIMARY KEY REFERENCES repos(repo_id) ON DELETE CASCADE,
			frontier TEXT NOT NULL, complete INTEGER NOT NULL,
			scanned INTEGER NOT NULL, limited INTEGER NOT NULL
		)`,
		// Old disk-cache connections may lack foreign_keys enforcement.
		`CREATE TRIGGER IF NOT EXISTS source_mentions_delete AFTER DELETE ON sources BEGIN
			DELETE FROM source_mentions WHERE repo_id = OLD.repo_id AND source_id = OLD.id;
			DELETE FROM source_mention_projection WHERE repo_id = OLD.repo_id AND source_id = OLD.id;
		END`,
		`CREATE TRIGGER IF NOT EXISTS source_mentions_kind_change AFTER UPDATE OF kind ON sources
			WHEN OLD.kind IN ('issue', 'issue_comment', 'pull_request', 'pr_comment')
			 AND NEW.kind NOT IN ('issue', 'issue_comment', 'pull_request', 'pr_comment') BEGIN
			DELETE FROM source_mentions WHERE repo_id = OLD.repo_id AND source_id = OLD.id;
			DELETE FROM source_mention_projection WHERE repo_id = OLD.repo_id AND source_id = OLD.id;
		END`,
		// The number alias is the only authority for turning a locator into
		// a stable target. An orphaned alias or wrong kind stays unresolved.
		`CREATE VIEW IF NOT EXISTS resolved_source_mentions AS
			SELECT m.repo_id, m.source_id, m.target_kind, m.target_number,
				CASE WHEN target.id <> legacy_target.id THEN NULL ELSE coalesce(target.id, legacy_target.id) END AS target_id,
				p.source_revision, p.limit_reason, 'mention' AS edge_type, 'extracted_text' AS evidence
			FROM source_mentions m
			JOIN source_mention_projection p ON p.repo_id = m.repo_id AND p.source_id = m.source_id
			LEFT JOIN identity_map a ON a.repo_id = m.repo_id AND a.alias_type = m.target_kind
				AND a.alias = CAST(m.target_number AS TEXT)
			LEFT JOIN sources target ON target.repo_id = a.repo_id AND target.id = a.source_id
				AND target.kind = m.target_kind
			LEFT JOIN identity_map legacy ON m.target_kind = 'issue' AND legacy.repo_id = m.repo_id
				AND legacy.alias_type = 'issues' AND legacy.alias = CAST(m.target_number AS TEXT)
			LEFT JOIN sources legacy_target ON legacy_target.repo_id = legacy.repo_id
				AND legacy_target.id = legacy.source_id AND legacy_target.kind = 'issue'`,
	} {
		if err := execTx(ctx, tx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func replaceSourceMentionsTx(ctx context.Context, tx *sql.Tx, repoID, sourceID, revision, body string, bodyBytes int64) (string, error) {
	refs, reason := extractMentions(body, bodyBytes)
	if revision == "" {
		// Legacy sources may lack a content revision. Fingerprint the
		// bounded window rather than reading or hashing an unbounded body.
		prefix := body[:min(len(body), mentionBodyLimit)]
		revision = fmt.Sprintf("window-sha256:%x:%d", sha256.Sum256([]byte(prefix)), bodyBytes)
	}
	if err := execTx(ctx, tx, `INSERT INTO source_mention_projection (repo_id, source_id, source_revision, limit_reason)
		VALUES (?, ?, ?, ?) ON CONFLICT(repo_id, source_id) DO UPDATE SET
		source_revision = excluded.source_revision, limit_reason = excluded.limit_reason`, repoID, sourceID, revision, reason); err != nil {
		return "", err
	}
	if err := execTx(ctx, tx, `DELETE FROM source_mentions WHERE repo_id = ? AND source_id = ?`, repoID, sourceID); err != nil {
		return "", err
	}
	if len(refs) == 0 {
		return reason, nil
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO source_mentions (repo_id, source_id, target_kind, target_number) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return "", err
	}
	defer stmt.Close()
	for _, ref := range refs {
		if _, err := stmt.ExecContext(ctx, repoID, sourceID, ref.kind, ref.number); err != nil {
			return "", err
		}
	}
	return reason, nil
}

type MentionBackfillResult struct {
	RepoID       string `json:"repo_id"`
	Complete     bool   `json:"complete"`
	Scanned      int    `json:"scanned"`
	Processed    int    `json:"processed"`
	Limited      int    `json:"limited"`
	ScannedTotal int    `json:"scanned_total"`
	LimitedTotal int    `json:"limited_total"`
}

// BackfillMentions commits a single schema-22 slice; the caller owns normal
// cache writer admission. The cursor is internal and never sent to callers.
func (s *SQLiteStore) BackfillMentions(ctx context.Context, repoID string, limit int) (MentionBackfillResult, error) {
	if limit < 1 || limit > MaxMentionBackfillLimit {
		return MentionBackfillResult{}, fmt.Errorf("mention backfill limit must be between 1 and %d", MaxMentionBackfillLimit)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return MentionBackfillResult{}, err
	}
	defer tx.Rollback()
	if err := requireRepoTx(ctx, tx, repoID); err != nil {
		return MentionBackfillResult{}, err
	}
	out := MentionBackfillResult{RepoID: repoID}
	frontier := ""
	err = tx.QueryRowContext(ctx, `SELECT frontier, complete, scanned, limited FROM source_mention_backfill WHERE repo_id = ?`, repoID).
		Scan(&frontier, &out.Complete, &out.ScannedTotal, &out.LimitedTotal)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return MentionBackfillResult{}, err
	}
	if out.Complete {
		return out, nil
	}
	// Advance over at most limit source identities, including ones already
	// projected on normal writes. Skipping those in SQL could scan the entire
	// already-indexed corpus merely to discover the next unprojected row.
	rows, err := tx.QueryContext(ctx, `SELECT s.id, s.kind, p.source_id IS NOT NULL
		FROM sources s LEFT JOIN source_mention_projection p ON p.repo_id = s.repo_id AND p.source_id = s.id
		WHERE s.repo_id = ? AND s.id > ? ORDER BY s.id LIMIT ?`, repoID, frontier, limit+1)
	if err != nil {
		return MentionBackfillResult{}, err
	}
	type row struct {
		id, kind  string
		projected bool
	}
	var batch []row
	for rows.Next() {
		var item row
		if err := rows.Scan(&item.id, &item.kind, &item.projected); err != nil {
			_ = rows.Close()
			return MentionBackfillResult{}, err
		}
		batch = append(batch, item)
	}
	if err := rows.Close(); err != nil {
		return MentionBackfillResult{}, err
	}
	if err := rows.Err(); err != nil {
		return MentionBackfillResult{}, err
	}
	out.Complete = len(batch) <= limit
	batch = batch[:min(len(batch), limit)]
	for _, item := range batch {
		frontier = item.id
		if item.projected || !mentionSource(item.kind) {
			continue
		}
		var revision, prefix string
		var size int64
		if err := tx.QueryRowContext(ctx, `SELECT content_hash, coalesce(substr(CAST(body AS BLOB), 1, ?), X''), length(CAST(body AS BLOB))
			FROM sources WHERE repo_id = ? AND id = ?`, mentionBodyLimit, repoID, item.id).Scan(&revision, &prefix, &size); err != nil {
			return MentionBackfillResult{}, err
		}
		reason, err := replaceSourceMentionsTx(ctx, tx, repoID, item.id, revision, prefix, size)
		if err != nil {
			return MentionBackfillResult{}, err
		}
		out.Processed++
		if reason != "" {
			out.Limited++
		}
	}
	out.Scanned = len(batch)
	out.ScannedTotal += out.Scanned
	out.LimitedTotal += out.Limited
	if err := execTx(ctx, tx, `INSERT INTO source_mention_backfill (repo_id, frontier, complete, scanned, limited)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT(repo_id) DO UPDATE SET
		frontier = excluded.frontier, complete = excluded.complete, scanned = excluded.scanned, limited = excluded.limited`,
		repoID, frontier, out.Complete, out.ScannedTotal, out.LimitedTotal); err != nil {
		return MentionBackfillResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return MentionBackfillResult{}, err
	}
	return out, nil
}
