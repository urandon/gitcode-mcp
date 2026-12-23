package adminhttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"gitcode-mcp/internal/graphlayout"
)

// SourceGraphLayoutRequest carries only the current browser-visible node
// placement and weighted edges. The backend computes the deterministic grid
// legalizer; it does not need cache access or provider credentials.
type SourceGraphLayoutRequest struct {
	CacheRef string             `json:"cache_ref"`
	RepoID   string             `json:"repo_id"`
	Nodes    []graphlayout.Node `json:"nodes"`
	Edges    []graphlayout.Edge `json:"edges"`
	Cell     float64            `json:"cell,omitempty"`
}

type SourceGraphLayoutProvider func(context.Context, SourceGraphLayoutRequest) (any, error)

func (c *Controller) layoutSourceGraph(w http.ResponseWriter, r *http.Request) {
	session, ok := c.authenticate(r)
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "unauthorized", "Admin session required.", "Run gitcode-mcp admin open.")
		return
	}
	if !c.validMutationOrigin(r) || !subtleEqual(r.Header.Get("X-CSRF-Token"), session.CSRF) {
		writeAPIError(w, http.StatusForbidden, "csrf_validation_failed", "The layout request did not pass same-origin CSRF validation.", "Reload the admin page and retry from the Graph tab.")
		return
	}
	if c.cfg.LayoutSourceGraph == nil {
		writeAPIError(w, http.StatusNotImplemented, "capability_unavailable", "This admin layout control is not available in the running daemon.", "Use the CLI capability catalog for the supported surface.")
		return
	}
	var req SourceGraphLayoutRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "The layout request is not valid.", "Send a bounded visible graph; the prototype accepts at most 2,000 nodes.")
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "The layout request contains trailing data.", "Send exactly one JSON object.")
		return
	}
	result, err := c.cfg.LayoutSourceGraph(r.Context(), req)
	if err != nil {
		var typed ControlError
		if errors.As(err, &typed) {
			writeControlError(w, typed)
			return
		}
		writeAPIError(w, http.StatusInternalServerError, "control_failed", "The requested layout could not be completed.", "Refresh the graph and try again.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"api_version": observationAPIVersion, "result": result})
}
