package adminhttp

import (
	"context"
	"net/http"
)

// SourceGraphQueryRequest is a cache-only graph read. CacheRef and RepoID
// select the observation target; all filtering and pagination fields are
// bounded by the shared service contract before a store is opened.
type SourceGraphQueryRequest struct {
	CacheRef   string `json:"cache_ref"`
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

type SourceGraphQueryProvider func(context.Context, SourceGraphQueryRequest) (any, error)

func (c *Controller) querySourceGraph(w http.ResponseWriter, r *http.Request) {
	applyControl(c, w, r, c.cfg.QuerySourceGraph, SourceGraphQueryRequest{}, false)
}
