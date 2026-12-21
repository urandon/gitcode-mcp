package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gitcode-mcp/internal/cache"
)

const (
	DefaultSourceGraphNodeLimit = 500
	MaxSourceGraphNodeLimit     = 2000
	DefaultSourceGraphEdgeLimit = 1000
	MaxSourceGraphEdgeLimit     = 5000
	SourceGraphSnapshotNodeCap  = 10000
	SourceGraphSnapshotEdgeCap  = 25000
)

type SourceGraphLimits struct {
	NodePageDefault   int `json:"node_page_default"`
	NodePageMax       int `json:"node_page_max"`
	EdgePageDefault   int `json:"edge_page_default"`
	EdgePageMax       int `json:"edge_page_max"`
	SnapshotNodeLimit int `json:"snapshot_node_limit"`
	SnapshotEdgeLimit int `json:"snapshot_edge_limit"`
}

var sourceGraphLimits = SourceGraphLimits{
	NodePageDefault:   DefaultSourceGraphNodeLimit,
	NodePageMax:       MaxSourceGraphNodeLimit,
	EdgePageDefault:   DefaultSourceGraphEdgeLimit,
	EdgePageMax:       MaxSourceGraphEdgeLimit,
	SnapshotNodeLimit: SourceGraphSnapshotNodeCap,
	SnapshotEdgeLimit: SourceGraphSnapshotEdgeCap,
}

type SourceGraphRequest struct {
	RepoID     string `json:"repo_id"`
	Mode       string `json:"mode,omitempty"`
	Limit      int    `json:"limit,omitempty"`
	Cursor     string `json:"cursor,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Query      string `json:"query,omitempty"`
	EdgeType   string `json:"edge_type,omitempty"`
	Origin     string `json:"origin,omitempty"`
	SourceKind string `json:"source_kind,omitempty"`
	SourceID   string `json:"source_id,omitempty"`
	TargetID   string `json:"target_id,omitempty"`
}

type SourceGraphResult struct {
	SchemaVersion string                  `json:"schema_version"`
	RepoID        string                  `json:"repo_id"`
	Revision      string                  `json:"revision"`
	GeneratedAt   time.Time               `json:"generated_at"`
	Mode          string                  `json:"mode"`
	State         string                  `json:"state"`
	Limit         int                     `json:"limit,omitempty"`
	Matched       int                     `json:"matched,omitempty"`
	Counts        cache.SourceGraphCounts `json:"counts"`
	Limits        SourceGraphLimits       `json:"limits"`
	Nodes         []cache.SourceGraphNode `json:"nodes,omitempty"`
	Edges         []cache.SourceGraphEdge `json:"edges,omitempty"`
	NextCursor    string                  `json:"next_cursor,omitempty"`
}

type sourceGraphCursor struct {
	Revision string `json:"r"`
	Offset   int    `json:"o"`
	Query    string `json:"q"`
}

func graphFilterToken(value string) bool {
	return relationshipFilterToken(value)
}

func sourceGraphLimit(limit, fallback, maximum int, field string) (int, error) {
	if limit == 0 {
		return fallback, nil
	}
	if limit < 1 || limit > maximum {
		return 0, ErrInvalidQuery{Field: field, Message: fmt.Sprintf("%s must be between 1 and %d", field, maximum)}
	}
	return limit, nil
}

func sourceGraphSnapshotFits(counts cache.SourceGraphCounts) bool {
	return counts.Nodes <= SourceGraphSnapshotNodeCap && counts.Edges <= SourceGraphSnapshotEdgeCap
}

func sourceGraphQueryFingerprint(repoID, mode string, req SourceGraphRequest) string {
	canonical := strings.Join([]string{
		repoID, mode, req.Kind, strings.TrimSpace(req.Query), req.EdgeType,
		req.Origin, req.SourceKind, req.SourceID, req.TargetID,
	}, "\x00")
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:16])
}

func parseSourceGraphCursor(raw string) (sourceGraphCursor, error) {
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return sourceGraphCursor{}, ErrInvalidQuery{Field: "cursor", Message: "cursor is invalid"}
	}
	var cursor sourceGraphCursor
	if err := json.Unmarshal(data, &cursor); err != nil || cursor.Offset < 0 || cursor.Revision == "" {
		return sourceGraphCursor{}, ErrInvalidQuery{Field: "cursor", Message: "cursor is invalid"}
	}
	return cursor, nil
}

func encodeSourceGraphCursor(revision string, offset int, queryFingerprint string) string {
	data, err := json.Marshal(sourceGraphCursor{Revision: revision, Offset: offset, Query: queryFingerprint})
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(data)
}

func decodeSourceGraphCursor(raw, revision, queryFingerprint string) (int, error) {
	cursor, err := parseSourceGraphCursor(raw)
	if err != nil {
		return 0, err
	}
	if cursor.Revision != revision {
		return 0, ErrInvalidQuery{Field: "cursor", Message: "snapshot changed; restart the graph from the first page"}
	}
	if cursor.Query != queryFingerprint {
		return 0, ErrInvalidQuery{Field: "cursor", Message: "cursor does not match this graph mode or filter; restart from the first page"}
	}
	return cursor.Offset, nil
}

func validateSourceGraphFilters(req SourceGraphRequest) error {
	if !graphFilterToken(req.Kind) {
		return ErrInvalidQuery{Field: "kind", Message: "kind must be a lowercase cache kind such as issue or pull_request"}
	}
	if utf8.RuneCountInString(req.Query) > 256 {
		return ErrInvalidQuery{Field: "query", Message: "query must be at most 256 characters"}
	}
	if !graphFilterToken(req.EdgeType) {
		return ErrInvalidQuery{Field: "edge_type", Message: "edge_type must be lowercase, such as mention or parent"}
	}
	if !graphFilterToken(req.SourceKind) {
		return ErrInvalidQuery{Field: "source_kind", Message: "source_kind must be a lowercase cache kind"}
	}
	switch req.Origin {
	case "", cache.RelationshipStoredLink, cache.RelationshipExtractedText, cache.RelationshipProviderConfirmed:
	default:
		return ErrInvalidQuery{Field: "origin", Message: "origin must be stored_link, extracted_text, or provider_confirmed"}
	}
	if len(req.SourceID) > 512 {
		return ErrInvalidQuery{Field: "source_id", Message: "stable source id must be at most 512 bytes"}
	}
	if len(req.TargetID) > 512 {
		return ErrInvalidQuery{Field: "target_id", Message: "stable source id must be at most 512 bytes"}
	}
	return nil
}

// ReadSourceGraph provides the one bounded cache-only graph contract shared by
// the Admin API and future non-browser consumers. A snapshot is optional and
// capped; larger graphs must use the node or edge page modes with cursors tied
// to a revision so stale continuation cannot mix two snapshots.
func (s *Service) ReadSourceGraph(ctx context.Context, req SourceGraphRequest) (SourceGraphResult, error) {
	if policyErr := s.authorizePolicy("ReadSourceGraph"); policyErr != nil {
		return SourceGraphResult{}, policyErr
	}
	repoID, err := s.requireRepo(ctx, req.RepoID, "source graph")
	if err != nil {
		return SourceGraphResult{}, err
	}
	if err := validateSourceGraphFilters(req); err != nil {
		return SourceGraphResult{}, err
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "snapshot"
	}
	queryFingerprint := ""
	if mode == "nodes" || mode == "edges" {
		queryFingerprint = sourceGraphQueryFingerprint(repoID, mode, req)
	}
	switch mode {
	case "snapshot":
		if req.Cursor != "" || req.Limit != 0 || req.Kind != "" || req.Query != "" || req.EdgeType != "" || req.Origin != "" || req.SourceKind != "" || req.SourceID != "" || req.TargetID != "" {
			return SourceGraphResult{}, ErrInvalidQuery{Field: "mode", Message: "snapshot mode does not accept page or filter arguments"}
		}
	case "summary":
		if req.Cursor != "" || req.Limit != 0 || req.Kind != "" || req.Query != "" || req.EdgeType != "" || req.Origin != "" || req.SourceKind != "" || req.SourceID != "" || req.TargetID != "" {
			return SourceGraphResult{}, ErrInvalidQuery{Field: "mode", Message: "summary mode does not accept page or filter arguments"}
		}
	case "nodes":
		if req.EdgeType != "" || req.Origin != "" || req.SourceKind != "" || req.SourceID != "" || req.TargetID != "" {
			return SourceGraphResult{}, ErrInvalidQuery{Field: "mode", Message: "node pages accept only node filters"}
		}
		if _, err := sourceGraphLimit(req.Limit, DefaultSourceGraphNodeLimit, MaxSourceGraphNodeLimit, "limit"); err != nil {
			return SourceGraphResult{}, err
		}
		if req.Cursor != "" {
			cursor, err := parseSourceGraphCursor(req.Cursor)
			if err != nil {
				return SourceGraphResult{}, err
			}
			if cursor.Query != queryFingerprint {
				return SourceGraphResult{}, ErrInvalidQuery{Field: "cursor", Message: "cursor does not match this graph mode or filter; restart from the first page"}
			}
		}
	case "edges":
		if req.Kind != "" || req.Query != "" {
			return SourceGraphResult{}, ErrInvalidQuery{Field: "mode", Message: "edge pages accept only edge filters"}
		}
		if _, err := sourceGraphLimit(req.Limit, DefaultSourceGraphEdgeLimit, MaxSourceGraphEdgeLimit, "limit"); err != nil {
			return SourceGraphResult{}, err
		}
		if req.Cursor != "" {
			cursor, err := parseSourceGraphCursor(req.Cursor)
			if err != nil {
				return SourceGraphResult{}, err
			}
			if cursor.Query != queryFingerprint {
				return SourceGraphResult{}, ErrInvalidQuery{Field: "cursor", Message: "cursor does not match this graph mode or filter; restart from the first page"}
			}
		}
	default:
		return SourceGraphResult{}, ErrInvalidQuery{Field: "mode", Message: "mode must be snapshot, nodes, edges, or summary"}
	}

	type graphReader interface {
		GetSourceGraphCounts(context.Context, string) (cache.SourceGraphCounts, error)
		SourceGraphDigest(context.Context, string) (string, error)
		ListSourceGraphNodes(context.Context, cache.SourceGraphNodeFilter) ([]cache.SourceGraphNode, error)
		CountSourceGraphNodes(context.Context, cache.SourceGraphNodeFilter) (int, error)
		ListSourceGraphEdges(context.Context, cache.SourceGraphEdgeFilter) ([]cache.SourceGraphEdge, error)
		CountSourceGraphEdges(context.Context, cache.SourceGraphEdgeFilter) (int, error)
	}
	reader := graphReader(s.store)
	if transactional, ok := s.store.(interface {
		BeginSourceGraphRead(context.Context) (*cache.SourceGraphRead, error)
	}); ok {
		snapshot, err := transactional.BeginSourceGraphRead(ctx)
		if err != nil {
			return SourceGraphResult{}, normalizeError(err, "source graph", repoID)
		}
		defer snapshot.Close()
		reader = snapshot
	}

	counts, err := reader.GetSourceGraphCounts(ctx, repoID)
	if err != nil {
		return SourceGraphResult{}, normalizeError(err, "source graph", repoID)
	}
	revision, err := reader.SourceGraphDigest(ctx, repoID)
	if err != nil {
		return SourceGraphResult{}, normalizeError(err, "source graph", repoID)
	}
	result := SourceGraphResult{
		SchemaVersion: "gitcode-mcp.source-graph.v1",
		RepoID:        repoID,
		Revision:      revision,
		GeneratedAt:   s.now().UTC(),
		Mode:          mode,
		Counts:        counts,
		Limits:        sourceGraphLimits,
	}

	switch mode {
	case "snapshot":
		if !sourceGraphSnapshotFits(counts) {
			result.State = "too_large"
			return result, nil
		}
		nodes, err := reader.ListSourceGraphNodes(ctx, cache.SourceGraphNodeFilter{RepoID: repoID})
		if err != nil {
			return SourceGraphResult{}, normalizeError(err, "source graph", repoID)
		}
		edges, err := reader.ListSourceGraphEdges(ctx, cache.SourceGraphEdgeFilter{RepoID: repoID})
		if err != nil {
			return SourceGraphResult{}, normalizeError(err, "source graph", repoID)
		}
		result.Nodes = nodes
		result.Edges = edges
		switch {
		case counts.Nodes == 0 && counts.Edges == 0:
			result.State = "empty"
		case len(nodes) != counts.Nodes || len(edges) != counts.Edges:
			result.State = "changed"
		default:
			result.State = "ready"
		}
		return result, nil
	case "summary":
		result.State = "ready"
		return result, nil
	case "nodes":
		limit, err := sourceGraphLimit(req.Limit, DefaultSourceGraphNodeLimit, MaxSourceGraphNodeLimit, "limit")
		if err != nil {
			return SourceGraphResult{}, err
		}
		fingerprint := queryFingerprint
		offset := 0
		if req.Cursor != "" {
			offset, err = decodeSourceGraphCursor(req.Cursor, revision, fingerprint)
			if err != nil {
				return SourceGraphResult{}, err
			}
		}
		filter := cache.SourceGraphNodeFilter{RepoID: repoID, Kind: req.Kind, Query: strings.TrimSpace(req.Query), Limit: limit + 1, Offset: offset}
		nodes, err := reader.ListSourceGraphNodes(ctx, filter)
		if err != nil {
			return SourceGraphResult{}, normalizeError(err, "source graph", repoID)
		}
		matched := counts.Nodes
		if req.Kind != "" || filter.Query != "" {
			matched, err = reader.CountSourceGraphNodes(ctx, cache.SourceGraphNodeFilter{RepoID: repoID, Kind: req.Kind, Query: filter.Query})
			if err != nil {
				return SourceGraphResult{}, normalizeError(err, "source graph", repoID)
			}
		}
		if req.Cursor != "" && offset >= matched {
			return SourceGraphResult{}, ErrInvalidQuery{Field: "cursor", Message: "cursor offset is outside the current graph page range"}
		}
		result.Limit = limit
		result.Matched = matched
		if len(nodes) > limit {
			nodes = nodes[:limit]
			result.NextCursor = encodeSourceGraphCursor(revision, offset+limit, fingerprint)
			result.State = "partial"
		} else if len(nodes) == 0 {
			result.State = "empty"
		} else {
			result.State = "ready"
		}
		result.Nodes = nodes
		return result, nil
	case "edges":
		limit, err := sourceGraphLimit(req.Limit, DefaultSourceGraphEdgeLimit, MaxSourceGraphEdgeLimit, "limit")
		if err != nil {
			return SourceGraphResult{}, err
		}
		fingerprint := queryFingerprint
		offset := 0
		if req.Cursor != "" {
			offset, err = decodeSourceGraphCursor(req.Cursor, revision, fingerprint)
			if err != nil {
				return SourceGraphResult{}, err
			}
		}
		filter := cache.SourceGraphEdgeFilter{RepoID: repoID, EdgeType: req.EdgeType, Origin: req.Origin, SourceKind: req.SourceKind, SourceID: req.SourceID, TargetID: req.TargetID, Limit: limit + 1, Offset: offset}
		edges, err := reader.ListSourceGraphEdges(ctx, filter)
		if err != nil {
			return SourceGraphResult{}, normalizeError(err, "source graph", repoID)
		}
		matched := counts.Edges
		if req.EdgeType != "" || req.Origin != "" || req.SourceKind != "" || req.SourceID != "" || req.TargetID != "" {
			matched, err = reader.CountSourceGraphEdges(ctx, cache.SourceGraphEdgeFilter{RepoID: repoID, EdgeType: req.EdgeType, Origin: req.Origin, SourceKind: req.SourceKind, SourceID: req.SourceID, TargetID: req.TargetID})
			if err != nil {
				return SourceGraphResult{}, normalizeError(err, "source graph", repoID)
			}
		}
		if req.Cursor != "" && offset >= matched {
			return SourceGraphResult{}, ErrInvalidQuery{Field: "cursor", Message: "cursor offset is outside the current graph page range"}
		}
		result.Limit = limit
		result.Matched = matched
		if len(edges) > limit {
			edges = edges[:limit]
			result.NextCursor = encodeSourceGraphCursor(revision, offset+limit, fingerprint)
			result.State = "partial"
		} else if len(edges) == 0 {
			result.State = "empty"
		} else {
			result.State = "ready"
		}
		result.Edges = edges
		return result, nil
	default:
		return SourceGraphResult{}, ErrInvalidQuery{Field: "mode", Message: "unsupported source graph mode"}
	}
}
