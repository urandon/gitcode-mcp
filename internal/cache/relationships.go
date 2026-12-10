package cache

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const (
	RelationshipStoredLink        = "stored_link"
	RelationshipExtractedText     = "extracted_text"
	RelationshipProviderConfirmed = "provider_confirmed"
)

type RelationshipQuery struct {
	RepoID, TargetID, EdgeType, Origin, SourceKind string
	Limit, Offset                                  int
}

type RelationshipEdge struct {
	SourceID, SourceKind, EdgeType, Origin string
	SourceRevision, SourceLimitReason      string
}

type MentionReadCoverage struct {
	BackfillState     string `json:"backfill_state"`
	TargetLocator     string `json:"target_locator"`
	SourceLimitsApply bool   `json:"source_limits_apply"`
	BackfillScanned   int    `json:"backfill_scanned,omitempty"`
	BackfillLimited   int    `json:"backfill_limited,omitempty"`
}

type RelationshipPage struct {
	TargetKind string
	Edges      []RelationshipEdge
	Mentions   MentionReadCoverage
}

// Use the reverse identity index to get the few number locators for the
// selected stable target. Match the schema-22 view's conflict rule: a valid
// alternate issue alias of the same number pointing elsewhere is ambiguous.
const targetMentionNumbersSQL = `SELECT DISTINCT CAST(a.alias AS INTEGER) AS number
	FROM identity_map a INDEXED BY idx_identity_source
	WHERE a.repo_id = ? AND a.source_id = ? AND a.alias_type IN (?, ?)
	  AND CAST(a.alias AS INTEGER) > 0 AND a.alias = CAST(CAST(a.alias AS INTEGER) AS TEXT)
	  AND NOT EXISTS (
		SELECT 1 FROM identity_map other
		JOIN sources target ON target.repo_id = other.repo_id AND target.id = other.source_id AND target.kind = ?
		WHERE other.repo_id = a.repo_id AND other.alias = a.alias AND other.alias_type IN (?, ?) AND other.source_id <> a.source_id
	  )`

func mentionNumberArgs(repoID, targetID, kind string) []any {
	alternate := kind
	if kind == "issue" {
		alternate = "issues"
	}
	return []any{repoID, targetID, kind, alternate, kind, kind, alternate}
}

func (s *SQLiteStore) ListIncomingRelationships(ctx context.Context, q RelationshipQuery) (RelationshipPage, error) {
	// This boundary also accepts the public limit-plus-one lookahead.
	if q.Limit < 1 || q.Limit > 101 || q.Offset < 0 {
		return RelationshipPage{}, fmt.Errorf("invalid relationship page bounds")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return RelationshipPage{}, err
	}
	defer tx.Rollback()

	out := RelationshipPage{Edges: []RelationshipEdge{}, Mentions: MentionReadCoverage{BackfillState: "not_applicable", TargetLocator: "not_applicable"}}
	err = tx.QueryRowContext(ctx, `SELECT kind FROM sources WHERE repo_id = ? AND id = ?`, q.RepoID, q.TargetID).Scan(&out.TargetKind)
	if errors.Is(err, sql.ErrNoRows) {
		return RelationshipPage{}, notFoundErr("source", q.TargetID)
	}
	if err != nil {
		return RelationshipPage{}, err
	}
	stored := (q.Origin == "" || q.Origin == RelationshipStoredLink) && q.EdgeType != "mention" && q.EdgeType != "provider_relation"
	mentions := (q.Origin == "" || q.Origin == RelationshipExtractedText) && (q.EdgeType == "" || q.EdgeType == "mention") &&
		(out.TargetKind == "issue" || out.TargetKind == "pull_request") && (q.SourceKind == "" || mentionSource(q.SourceKind))
	if mentions {
		out.Mentions, err = relationshipMentionCoverage(ctx, tx, q.RepoID, q.TargetID, out.TargetKind)
		if err != nil {
			return RelationshipPage{}, err
		}
		mentions = out.Mentions.TargetLocator == "resolved"
	}
	if !stored && !mentions {
		return out, nil
	}
	query, args := incomingRelationshipsSQL(q, out.TargetKind, stored, mentions)
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return RelationshipPage{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var edge RelationshipEdge
		if err := rows.Scan(&edge.SourceID, &edge.SourceKind, &edge.EdgeType, &edge.Origin, &edge.SourceRevision, &edge.SourceLimitReason); err != nil {
			return RelationshipPage{}, err
		}
		out.Edges = append(out.Edges, edge)
	}
	if err := rows.Err(); err != nil {
		return RelationshipPage{}, err
	}
	return out, nil
}

func relationshipMentionCoverage(ctx context.Context, tx *sql.Tx, repoID, targetID, kind string) (MentionReadCoverage, error) {
	out := MentionReadCoverage{BackfillState: "schema_unavailable", TargetLocator: "unknown"}
	var version int
	if err := tx.QueryRowContext(ctx, `SELECT version FROM schema_version LIMIT 1`).Scan(&version); err != nil {
		return out, err
	}
	if version < mentionProjectionSchemaVersion {
		return out, nil
	}
	out.SourceLimitsApply = true
	var completed bool
	err := tx.QueryRowContext(ctx, `SELECT complete, scanned, limited FROM source_mention_backfill WHERE repo_id = ?`, repoID).
		Scan(&completed, &out.BackfillScanned, &out.BackfillLimited)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		out.BackfillState = "not_started"
	case err != nil:
		return out, err
	case completed:
		out.BackfillState = "complete"
	default:
		out.BackfillState = "in_progress"
	}
	var hasLocator bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS ("+targetMentionNumbersSQL+")", mentionNumberArgs(repoID, targetID, kind)...).Scan(&hasLocator); err != nil {
		return out, err
	}
	out.TargetLocator = "no_resolvable_number"
	if hasLocator {
		out.TargetLocator = "resolved"
	}
	return out, nil
}

func incomingRelationshipsSQL(q RelationshipQuery, kind string, stored, mentions bool) (string, []any) {
	var args []any
	var branches []string
	prefix := "WITH "
	if mentions {
		prefix += "target_numbers AS (" + targetMentionNumbersSQL + "), "
		args = append(args, mentionNumberArgs(q.RepoID, q.TargetID, kind)...)
	}
	if stored {
		// Collapse duplicate link labels and do not read them. Reserved edge
		// names cannot impersonate mention or provider evidence through links.
		branches = append(branches, `SELECT DISTINCT l.source_id, s.kind AS source_kind, l.kind AS edge_type, 'stored_link' AS origin
			FROM links l INDEXED BY idx_links_target
			JOIN sources s ON s.repo_id = l.repo_id AND s.id = l.source_id
			WHERE l.repo_id = ? AND l.target_id = ? AND lower(trim(l.kind)) NOT IN ('', 'mention', 'provider_relation')
			  AND (? = '' OR l.kind = ?) AND (? = '' OR s.kind = ?)`)
		args = append(args, q.RepoID, q.TargetID, q.EdgeType, q.EdgeType, q.SourceKind, q.SourceKind)
	}
	if mentions {
		// Drive indexed probes from target number aliases, not an incoming
		// scan of the resolved view or all mentions in the repository.
		branches = append(branches, `SELECT DISTINCT m.source_id, s.kind AS source_kind, 'mention' AS edge_type, 'extracted_text' AS origin
			FROM target_numbers n
			CROSS JOIN source_mentions m INDEXED BY idx_source_mentions_target
				ON m.repo_id = ? AND m.target_kind = ? AND m.target_number = n.number
			JOIN source_mention_projection p ON p.repo_id = m.repo_id AND p.source_id = m.source_id
			JOIN sources s ON s.repo_id = m.repo_id AND s.id = m.source_id
			WHERE s.kind IN ('issue', 'issue_comment', 'pull_request', 'pr_comment')
			  AND (? = '' OR s.kind = ?)`)
		args = append(args, q.RepoID, kind, q.SourceKind, q.SourceKind)
	}
	query := prefix + "page AS (SELECT * FROM (" + strings.Join(branches, " UNION ALL ") +
		") ORDER BY source_id, edge_type, origin LIMIT ? OFFSET ?) "
	args = append(args, q.Limit, q.Offset)
	if mentions {
		query += `SELECT e.source_id, e.source_kind, e.edge_type, e.origin, coalesce(p.source_revision, ''), coalesce(p.limit_reason, '')
			FROM page e LEFT JOIN source_mention_projection p ON e.origin = 'extracted_text' AND p.repo_id = ? AND p.source_id = e.source_id`
		args = append(args, q.RepoID)
	} else {
		query += `SELECT e.source_id, e.source_kind, e.edge_type, e.origin, '', '' FROM page e`
	}
	query += " ORDER BY e.source_id, e.edge_type, e.origin"
	return query, args
}
