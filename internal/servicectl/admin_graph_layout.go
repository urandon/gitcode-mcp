package servicectl

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"gitcode-mcp/internal/adminhttp"
	"gitcode-mcp/internal/graphlayout"
)

const edaLayoutNodeLimit = 2000

// LayoutSourceGraph runs the bounded, deterministic graph-placement solver in
// the daemon rather than blocking the Admin browser. It does not read cache
// rows or contact a provider; the browser sends the current visible graph.
func (m *AdminControlManager) LayoutSourceGraph(ctx context.Context, req adminhttp.SourceGraphLayoutRequest) (any, error) {
	if policyErr := m.manager.requirePolicy("admin", "QuerySourceGraph"); policyErr != nil {
		return nil, adminControlError(policyErr)
	}
	if strings.TrimSpace(req.CacheRef) == "" || strings.TrimSpace(req.RepoID) == "" {
		return nil, controlError(http.StatusBadRequest, "invalid_request", "cache_ref and repo_id are required.", "Select a repository graph and retry.")
	}
	if len(req.Nodes) > edaLayoutNodeLimit {
		return nil, controlError(http.StatusBadRequest, "layout_too_large", "The EDA-like prototype accepts at most 2,000 visible nodes.", "Narrow the scope, kind, or layer filters and retry.")
	}
	result, err := graphlayout.SolveEDAContext(ctx, req.Nodes, req.Edges, req.Cell)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		if errors.Is(err, graphlayout.ErrInvalidInput) {
			return nil, controlError(http.StatusBadRequest, "invalid_layout_input", "The layout graph is invalid or exceeds its bounds.", "Send at most 2,000 unique finite nodes and 60,000 weighted edges.")
		}
		return nil, controlError(http.StatusUnprocessableEntity, "layout_failed", "The EDA legalizer could not find a complete grid assignment.", "Reduce the visible graph or switch to Force.")
	}
	return map[string]any{
		"cache_ref": strings.TrimSpace(req.CacheRef),
		"repo_id":   strings.TrimSpace(req.RepoID),
		"layout":    result,
	}, nil
}
