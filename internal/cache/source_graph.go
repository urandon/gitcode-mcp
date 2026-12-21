package cache

import (
	"context"
	"database/sql"
	"strings"
)

// SourceGraphNode is the bounded, UI-facing projection of a cached source.
// Bodies and identifiers that are not needed by the graph view stay in the
// source record and are never loaded for graph reads.
type SourceGraphNode struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Path   string `json:"path"`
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

// sourceGraphEdgesCTE canonicalizes stored links and extracted mentions into
// one deduplicated edge stream. Stored links retain their native link kind as
// the edge type; reserved names must not impersonate mention evidence.
const sourceGraphEdgesCTE = `WITH graph_edges(source_id, target_id, source_kind, edge_type, origin) AS (
	SELECT DISTINCT l.source_id, l.target_id, s.kind, lower(trim(l.kind)), 'stored_link'
	FROM links l
	JOIN sources s ON s.repo_id = l.repo_id AND s.id = l.source_id
	WHERE l.repo_id = ? AND lower(trim(l.kind)) NOT IN ('', 'mention', 'provider_relation')
	UNION ALL
	SELECT DISTINCT r.source_id, r.target_id, s.kind, 'mention', 'extracted_text'
	FROM resolved_source_mentions r
	JOIN sources s ON s.repo_id = r.repo_id AND s.id = r.source_id
	WHERE r.repo_id = ? AND r.target_id IS NOT NULL
	  AND s.kind IN ('issue', 'issue_comment', 'pull_request', 'pr_comment')
)`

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

func (s *SQLiteStore) ListSourceGraphNodes(ctx context.Context, filter SourceGraphNodeFilter) ([]SourceGraphNode, error) {
	where, args := sourceGraphNodeFilters(filter)
	query := `SELECT id, kind, title, status, path FROM sources WHERE ` + where + ` ORDER BY id`
	if filter.Limit > 0 {
		query += ` LIMIT ? OFFSET ?`
		args = append(args, filter.Limit, filter.Offset)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	nodes := make([]SourceGraphNode, 0)
	for rows.Next() {
		var node SourceGraphNode
		if err := rows.Scan(&node.ID, &node.Kind, &node.Title, &node.Status, &node.Path); err != nil {
			return nil, err
		}
		nodes = append(nodes, node)
	}
	return nodes, rows.Err()
}

func (s *SQLiteStore) CountSourceGraphNodes(ctx context.Context, filter SourceGraphNodeFilter) (int, error) {
	where, args := sourceGraphNodeFilters(filter)
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM sources WHERE `+where, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *SQLiteStore) ListSourceGraphEdges(ctx context.Context, filter SourceGraphEdgeFilter) ([]SourceGraphEdge, error) {
	where, args := sourceGraphFilters(filter)
	query := sourceGraphEdgesCTE + ` SELECT source_id, target_id, source_kind, edge_type, origin FROM graph_edges WHERE ` + where +
		` ORDER BY source_id, target_id, edge_type, origin`
	args = append([]any{filter.RepoID, filter.RepoID}, args...)
	if filter.Limit > 0 {
		query += ` LIMIT ? OFFSET ?`
		args = append(args, filter.Limit, filter.Offset)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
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

func (s *SQLiteStore) CountSourceGraphEdges(ctx context.Context, filter SourceGraphEdgeFilter) (int, error) {
	where, args := sourceGraphFilters(filter)
	var count int
	query := sourceGraphEdgesCTE + ` SELECT count(*) FROM graph_edges WHERE ` + where
	args = append([]any{filter.RepoID, filter.RepoID}, args...)
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *SQLiteStore) GetSourceGraphCounts(ctx context.Context, repoID string) (SourceGraphCounts, error) {
	out := SourceGraphCounts{
		NodesByKind:     []SourceGraphFacet{},
		EdgesByType:     []SourceGraphFacet{},
		EdgesByOrigin:   []SourceGraphFacet{},
		MentionBackfill: "not_applicable",
	}

	kindRows, err := s.db.QueryContext(ctx, `SELECT kind, count(*) FROM sources WHERE repo_id = ? GROUP BY kind ORDER BY kind`, repoID)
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

	typeRow, err := s.db.QueryContext(ctx, sourceGraphEdgesCTE+` SELECT edge_type, origin, count(*) FROM graph_edges GROUP BY edge_type, origin ORDER BY edge_type, origin`, repoID, repoID)
	if err != nil {
		return SourceGraphCounts{}, err
	}
	edgeTypes := map[string]int{}
	origins := map[string]int{}
	for typeRow.Next() {
		var edgeType, origin string
		var count int
		if err := typeRow.Scan(&edgeType, &origin, &count); err != nil {
			typeRow.Close()
			return SourceGraphCounts{}, err
		}
		out.Edges += count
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

	if err := s.db.QueryRowContext(ctx, sourceGraphEdgesCTE+` SELECT count(*) FROM graph_edges WHERE source_id = target_id AND edge_type = 'mention' AND origin = 'extracted_text'`, repoID, repoID).Scan(&out.SelfMentions); err != nil {
		return SourceGraphCounts{}, err
	}

	var complete bool
	err = s.db.QueryRowContext(ctx, `SELECT complete, scanned, limited FROM source_mention_backfill WHERE repo_id = ?`, repoID).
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
	return out, nil
}

func sortGraphFacets(facets []SourceGraphFacet) {
	for i := 1; i < len(facets); i++ {
		for j := i; j > 0 && facets[j].Name < facets[j-1].Name; j-- {
			facets[j], facets[j-1] = facets[j-1], facets[j]
		}
	}
}
