package cache

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"hash"
	"strings"
)

// SourceGraphNode is the bounded, UI-facing projection of a cached source.
// Bodies and identifiers that are not needed by the graph view stay in the
// source record and are never loaded for graph reads.
type SourceGraphNode struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Path      string `json:"path"`
	CreatedAt string `json:"created_at,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

// SourceGraphEdge is one canonical typed relationship. Provider-confirmed
// relations are not ingested and therefore do not appear here.
type SourceGraphEdge struct {
	SourceID   string `json:"source_id"`
	TargetID   string `json:"target_id"`
	SourceKind string `json:"source_kind"`
	EdgeType   string `json:"edge_type"`
	Origin     string `json:"origin"`
}

type SourceGraphFacet struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type SourceGraphCounts struct {
	Nodes                  int                `json:"nodes"`
	Edges                  int                `json:"edges"`
	SelfMentions           int                `json:"self_mentions"`
	NodesByKind            []SourceGraphFacet `json:"nodes_by_kind"`
	EdgesByType            []SourceGraphFacet `json:"edges_by_type"`
	EdgesByOrigin          []SourceGraphFacet `json:"edges_by_origin"`
	MentionBackfill        string             `json:"mention_backfill"`
	MentionBackfillScanned int                `json:"mention_backfill_scanned"`
	MentionBackfillLimited int                `json:"mention_backfill_limited"`
}

type SourceGraphNodeFilter struct {
	RepoID string
	Kind   string
	Query  string
	Limit  int
	Offset int
}

type SourceGraphEdgeFilter struct {
	RepoID     string
	EdgeType   string
	Origin     string
	SourceKind string
	SourceID   string
	TargetID   string
	Limit      int
	Offset     int
}

type sourceGraphQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// sourceGraphEdgesCTE canonicalizes stored links and extracted mentions into
// one deduplicated edge stream. Stored links retain their native link kind as
// the edge type; reserved names must not impersonate mention evidence. Older
// compatible caches have no mention projection yet; their stored structural
// links remain readable and mention coverage is reported as unavailable.
func sourceGraphEdgesCTE(includeMentions bool) string {
	stored := `SELECT DISTINCT l.source_id, l.target_id, s.kind, lower(trim(l.kind)), 'stored_link'
	FROM links l
	JOIN sources s ON s.repo_id = l.repo_id AND s.id = l.source_id
	WHERE l.repo_id = ? AND lower(trim(l.kind)) NOT IN ('', 'mention', 'provider_relation')`
	if !includeMentions {
		return `WITH graph_edges(source_id, target_id, source_kind, edge_type, origin) AS (` + stored + `)`
	}
	return `WITH graph_edges(source_id, target_id, source_kind, edge_type, origin) AS (` + stored + `
	UNION ALL
	SELECT DISTINCT r.source_id, r.target_id, s.kind, 'mention', 'extracted_text'
	FROM resolved_source_mentions r
	JOIN sources s ON s.repo_id = r.repo_id AND s.id = r.source_id
	WHERE r.repo_id = ? AND r.target_id IS NOT NULL
	  AND s.kind IN ('issue', 'issue_comment', 'pull_request', 'pr_comment')
)`
}

func sourceGraphEdgeArgs(repoID string, includeMentions bool) []any {
	if includeMentions {
		return []any{repoID, repoID}
	}
	return []any{repoID}
}

func sourceGraphMentionsAvailable(ctx context.Context, q sourceGraphQuerier) (bool, error) {
	var version int
	err := q.QueryRowContext(ctx, `SELECT version FROM schema_version LIMIT 1`).Scan(&version)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return version >= mentionProjectionSchemaVersion, nil
}

func sourceGraphFilters(filter SourceGraphEdgeFilter) (string, []any) {
	clauses := []string{"1 = 1"}
	args := make([]any, 0, 5)
	if filter.EdgeType != "" {
		clauses = append(clauses, "edge_type = ?")
		args = append(args, filter.EdgeType)
	}
	if filter.Origin != "" {
		clauses = append(clauses, "origin = ?")
		args = append(args, filter.Origin)
	}
	if filter.SourceKind != "" {
		clauses = append(clauses, "source_kind = ?")
		args = append(args, filter.SourceKind)
	}
	if filter.SourceID != "" {
		clauses = append(clauses, "source_id = ?")
		args = append(args, filter.SourceID)
	}
	if filter.TargetID != "" {
		clauses = append(clauses, "target_id = ?")
		args = append(args, filter.TargetID)
	}
	return strings.Join(clauses, " AND "), args
}

func sourceGraphNodeFilters(filter SourceGraphNodeFilter) (string, []any) {
	clauses := []string{"repo_id = ?"}
	args := []any{filter.RepoID}
	if filter.Kind != "" {
		clauses = append(clauses, "kind = ?")
		args = append(args, filter.Kind)
	}
	if filter.Query != "" {
		clauses = append(clauses, "(instr(lower(id), lower(?)) > 0 OR instr(lower(title), lower(?)) > 0)")
		args = append(args, filter.Query, filter.Query)
	}
	return strings.Join(clauses, " AND "), args
}

func listSourceGraphNodes(ctx context.Context, q sourceGraphQuerier, filter SourceGraphNodeFilter) ([]SourceGraphNode, error) {
	where, args := sourceGraphNodeFilters(filter)
	query := `SELECT id, kind, title, status, path, created_at, updated_at FROM sources WHERE ` + where + ` ORDER BY id`
	if filter.Limit > 0 {
		query += ` LIMIT ? OFFSET ?`
		args = append(args, filter.Limit, filter.Offset)
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	nodes := make([]SourceGraphNode, 0)
	for rows.Next() {
		var node SourceGraphNode
		if err := rows.Scan(&node.ID, &node.Kind, &node.Title, &node.Status, &node.Path, &node.CreatedAt, &node.UpdatedAt); err != nil {
			return nil, err
		}
		nodes = append(nodes, node)
	}
	return nodes, rows.Err()
}

func (s *SQLiteStore) ListSourceGraphNodes(ctx context.Context, filter SourceGraphNodeFilter) ([]SourceGraphNode, error) {
	return listSourceGraphNodes(ctx, s.db, filter)
}

func countSourceGraphNodes(ctx context.Context, q sourceGraphQuerier, filter SourceGraphNodeFilter) (int, error) {
	where, args := sourceGraphNodeFilters(filter)
	var count int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM sources WHERE `+where, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *SQLiteStore) CountSourceGraphNodes(ctx context.Context, filter SourceGraphNodeFilter) (int, error) {
	return countSourceGraphNodes(ctx, s.db, filter)
}

func listSourceGraphEdges(ctx context.Context, q sourceGraphQuerier, filter SourceGraphEdgeFilter) ([]SourceGraphEdge, error) {
	includeMentions, err := sourceGraphMentionsAvailable(ctx, q)
	if err != nil {
		return nil, err
	}
	where, args := sourceGraphFilters(filter)
	query := sourceGraphEdgesCTE(includeMentions) + ` SELECT source_id, target_id, source_kind, edge_type, origin FROM graph_edges WHERE ` + where +
		` ORDER BY source_id, target_id, edge_type, origin`
	args = append(sourceGraphEdgeArgs(filter.RepoID, includeMentions), args...)
	if filter.Limit > 0 {
		query += ` LIMIT ? OFFSET ?`
		args = append(args, filter.Limit, filter.Offset)
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	edges := make([]SourceGraphEdge, 0)
	for rows.Next() {
		var edge SourceGraphEdge
		if err := rows.Scan(&edge.SourceID, &edge.TargetID, &edge.SourceKind, &edge.EdgeType, &edge.Origin); err != nil {
			return nil, err
		}
		edges = append(edges, edge)
	}
	return edges, rows.Err()
}

func (s *SQLiteStore) ListSourceGraphEdges(ctx context.Context, filter SourceGraphEdgeFilter) ([]SourceGraphEdge, error) {
	return listSourceGraphEdges(ctx, s.db, filter)
}

func countSourceGraphEdges(ctx context.Context, q sourceGraphQuerier, filter SourceGraphEdgeFilter) (int, error) {
	includeMentions, err := sourceGraphMentionsAvailable(ctx, q)
	if err != nil {
		return 0, err
	}
	where, args := sourceGraphFilters(filter)
	var count int
	query := sourceGraphEdgesCTE(includeMentions) + ` SELECT count(*) FROM graph_edges WHERE ` + where
	args = append(sourceGraphEdgeArgs(filter.RepoID, includeMentions), args...)
	if err := q.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *SQLiteStore) CountSourceGraphEdges(ctx context.Context, filter SourceGraphEdgeFilter) (int, error) {
	return countSourceGraphEdges(ctx, s.db, filter)
}

func getSourceGraphCounts(ctx context.Context, q sourceGraphQuerier, repoID string) (SourceGraphCounts, error) {
	out := SourceGraphCounts{
		NodesByKind:     []SourceGraphFacet{},
		EdgesByType:     []SourceGraphFacet{},
		EdgesByOrigin:   []SourceGraphFacet{},
		MentionBackfill: "not_applicable",
	}

	includeMentions, err := sourceGraphMentionsAvailable(ctx, q)
	if err != nil {
		return SourceGraphCounts{}, err
	}
	kindRows, err := q.QueryContext(ctx, `SELECT kind, count(*) FROM sources WHERE repo_id = ? GROUP BY kind ORDER BY kind`, repoID)
	if err != nil {
		return SourceGraphCounts{}, err
	}
	for kindRows.Next() {
		var facet SourceGraphFacet
		if err := kindRows.Scan(&facet.Name, &facet.Count); err != nil {
			kindRows.Close()
			return SourceGraphCounts{}, err
		}
		out.Nodes += facet.Count
		out.NodesByKind = append(out.NodesByKind, facet)
	}
	if err := kindRows.Err(); err != nil {
		kindRows.Close()
		return SourceGraphCounts{}, err
	}
	if err := kindRows.Close(); err != nil {
		return SourceGraphCounts{}, err
	}

	typeRow, err := q.QueryContext(ctx, sourceGraphEdgesCTE(includeMentions)+` SELECT edge_type, origin, count(*), sum(CASE WHEN source_id = target_id AND edge_type = 'mention' AND origin = 'extracted_text' THEN 1 ELSE 0 END) FROM graph_edges GROUP BY edge_type, origin ORDER BY edge_type, origin`, sourceGraphEdgeArgs(repoID, includeMentions)...)
	if err != nil {
		return SourceGraphCounts{}, err
	}
	edgeTypes := map[string]int{}
	origins := map[string]int{}
	for typeRow.Next() {
		var edgeType, origin string
		var count, selfMentions int
		if err := typeRow.Scan(&edgeType, &origin, &count, &selfMentions); err != nil {
			typeRow.Close()
			return SourceGraphCounts{}, err
		}
		out.Edges += count
		out.SelfMentions += selfMentions
		edgeTypes[edgeType] += count
		origins[origin] += count
	}
	if err := typeRow.Err(); err != nil {
		typeRow.Close()
		return SourceGraphCounts{}, err
	}
	if err := typeRow.Close(); err != nil {
		return SourceGraphCounts{}, err
	}
	for name, count := range edgeTypes {
		out.EdgesByType = append(out.EdgesByType, SourceGraphFacet{Name: name, Count: count})
	}
	for name, count := range origins {
		out.EdgesByOrigin = append(out.EdgesByOrigin, SourceGraphFacet{Name: name, Count: count})
	}
	// SQLite's map-backed projection above is intentionally sorted here so
	// callers never depend on Go map iteration order.
	sortGraphFacets(out.EdgesByType)
	sortGraphFacets(out.EdgesByOrigin)

	if !includeMentions {
		out.MentionBackfill = "schema_unavailable"
	} else {
		var complete bool
		err = q.QueryRowContext(ctx, `SELECT complete, scanned, limited FROM source_mention_backfill WHERE repo_id = ?`, repoID).
			Scan(&complete, &out.MentionBackfillScanned, &out.MentionBackfillLimited)
		switch {
		case err == sql.ErrNoRows:
			out.MentionBackfill = "not_started"
		case err != nil:
			return SourceGraphCounts{}, err
		case complete:
			out.MentionBackfill = "complete"
		default:
			out.MentionBackfill = "in_progress"
		}
	}
	return out, nil
}

func (s *SQLiteStore) GetSourceGraphCounts(ctx context.Context, repoID string) (SourceGraphCounts, error) {
	return getSourceGraphCounts(ctx, s.db, repoID)
}

func sortGraphFacets(facets []SourceGraphFacet) {
	for i := 1; i < len(facets); i++ {
		for j := i; j > 0 && facets[j].Name < facets[j-1].Name; j-- {
			facets[j], facets[j-1] = facets[j-1], facets[j]
		}
	}
}

func hashSourceGraphFields(digest hash.Hash, fields ...string) {
	var size [8]byte
	for _, field := range fields {
		binary.LittleEndian.PutUint64(size[:], uint64(len(field)))
		_, _ = digest.Write(size[:])
		_, _ = digest.Write([]byte(field))
	}
}

// SourceGraphDigest hashes every graph-visible node field, canonical typed
// edge, and mention-backfill coverage value. A read transaction holds the
// same SQLite snapshot as the counts and rows that accompany this revision.
// Creation and update timestamps are graph-visible because the timeline
// layout uses both; changing either one must invalidate a pagination cursor.
func sourceGraphDigest(ctx context.Context, q sourceGraphQuerier, repoID string) (string, error) {
	digest := sha256.New()
	includeMentions, err := sourceGraphMentionsAvailable(ctx, q)
	if err != nil {
		return "", err
	}
	nodes, err := q.QueryContext(ctx, `SELECT id, kind, title, status, path, created_at, updated_at FROM sources WHERE repo_id = ? ORDER BY id`, repoID)
	if err != nil {
		return "", err
	}
	for nodes.Next() {
		var id, kind, title, status, path, createdAt, updatedAt string
		if err := nodes.Scan(&id, &kind, &title, &status, &path, &createdAt, &updatedAt); err != nil {
			nodes.Close()
			return "", err
		}
		hashSourceGraphFields(digest, "node", id, kind, title, status, path, createdAt, updatedAt)
	}
	if err := nodes.Err(); err != nil {
		nodes.Close()
		return "", err
	}
	if err := nodes.Close(); err != nil {
		return "", err
	}
	edges, err := q.QueryContext(ctx, sourceGraphEdgesCTE(includeMentions)+`
		SELECT source_id, target_id, source_kind, edge_type, origin
		FROM graph_edges ORDER BY source_id, target_id, edge_type, origin`,
		sourceGraphEdgeArgs(repoID, includeMentions)...)
	if err != nil {
		return "", err
	}
	for edges.Next() {
		var sourceID, targetID, sourceKind, edgeType, origin string
		if err := edges.Scan(&sourceID, &targetID, &sourceKind, &edgeType, &origin); err != nil {
			edges.Close()
			return "", err
		}
		hashSourceGraphFields(digest, "edge", sourceID, targetID, sourceKind, edgeType, origin)
	}
	if err := edges.Err(); err != nil {
		edges.Close()
		return "", err
	}
	if err := edges.Close(); err != nil {
		return "", err
	}
	if !includeMentions {
		hashSourceGraphFields(digest, "coverage", "schema_unavailable")
	} else {
		var complete, scanned, limited int
		err := q.QueryRowContext(ctx, `SELECT complete, scanned, limited FROM source_mention_backfill WHERE repo_id = ?`, repoID).
			Scan(&complete, &scanned, &limited)
		switch {
		case err == sql.ErrNoRows:
			hashSourceGraphFields(digest, "coverage", "not_started")
		case err != nil:
			return "", err
		default:
			hashSourceGraphFields(digest, "coverage", "backfill",
				string(rune('0'+complete)), intString(scanned), intString(limited))
		}
	}
	return "g1-" + hex.EncodeToString(digest.Sum(nil)), nil
}

func intString(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [24]byte
	index := len(digits)
	for value > 0 {
		index--
		digits[index] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[index:])
}

// SourceGraphRead keeps all graph counts, rows, coverage, and digest reads on
// one SQLite read transaction so a page never mixes two cache revisions.
type SourceGraphRead struct {
	tx *sql.Tx
}

func (s *SQLiteStore) BeginSourceGraphRead(ctx context.Context) (*SourceGraphRead, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	return &SourceGraphRead{tx: tx}, nil
}

func (r *SourceGraphRead) Close() error {
	if r == nil || r.tx == nil {
		return nil
	}
	return r.tx.Rollback()
}

func (r *SourceGraphRead) GetSourceGraphCounts(ctx context.Context, repoID string) (SourceGraphCounts, error) {
	return getSourceGraphCounts(ctx, r.tx, repoID)
}

func (r *SourceGraphRead) ListSourceGraphNodes(ctx context.Context, filter SourceGraphNodeFilter) ([]SourceGraphNode, error) {
	return listSourceGraphNodes(ctx, r.tx, filter)
}

func (r *SourceGraphRead) CountSourceGraphNodes(ctx context.Context, filter SourceGraphNodeFilter) (int, error) {
	return countSourceGraphNodes(ctx, r.tx, filter)
}

func (r *SourceGraphRead) ListSourceGraphEdges(ctx context.Context, filter SourceGraphEdgeFilter) ([]SourceGraphEdge, error) {
	return listSourceGraphEdges(ctx, r.tx, filter)
}

func (r *SourceGraphRead) CountSourceGraphEdges(ctx context.Context, filter SourceGraphEdgeFilter) (int, error) {
	return countSourceGraphEdges(ctx, r.tx, filter)
}

func (r *SourceGraphRead) SourceGraphDigest(ctx context.Context, repoID string) (string, error) {
	return sourceGraphDigest(ctx, r.tx, repoID)
}

func (s *SQLiteStore) SourceGraphDigest(ctx context.Context, repoID string) (string, error) {
	return sourceGraphDigest(ctx, s.db, repoID)
}
