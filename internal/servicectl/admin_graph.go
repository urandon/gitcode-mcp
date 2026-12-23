package servicectl

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"gitcode-mcp/internal/adminhttp"
	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/service"
)

// QuerySourceGraph opens only the selected managed cache read-only and runs
// the bounded shared-service graph contract. It never opens a provider client
// or constructs a write path.
func (m *AdminControlManager) QuerySourceGraph(ctx context.Context, req adminhttp.SourceGraphQueryRequest) (any, error) {
	if policyErr := m.manager.requirePolicy("admin", "QuerySourceGraph"); policyErr != nil {
		return nil, adminControlError(policyErr)
	}
	path, err := m.resolveManagedCachePath(ctx, strings.TrimSpace(req.CacheRef))
	if err != nil {
		return nil, err
	}
	store, err := cache.NewSQLiteReadOnlyStore(ctx, path)
	if err != nil {
		return nil, adminControlError(err)
	}
	defer store.Close()
	svc := service.New(store)
	if err := svc.BindCapabilityPolicy(m.manager.instancePolicy()); err != nil {
		return nil, adminControlError(err)
	}
	result, err := svc.ReadSourceGraph(ctx, service.SourceGraphRequest{
		RepoID: strings.TrimSpace(req.RepoID), Mode: req.Mode, Limit: req.Limit,
		Cursor: req.Cursor, Kind: req.Kind, Query: req.Query, EdgeType: req.EdgeType,
		Origin: req.Origin, SourceKind: req.SourceKind, SourceID: req.SourceID, TargetID: req.TargetID,
	})
	if err != nil {
		var invalid service.ErrInvalidQuery
		if errors.As(err, &invalid) {
			return nil, controlError(http.StatusBadRequest, "invalid_query", invalid.Message, "Correct the bounded graph request and retry.")
		}
		return nil, adminControlError(err)
	}
	result.RepoID = strings.TrimSpace(req.RepoID)
	return map[string]any{"cache_ref": strings.TrimSpace(req.CacheRef), "repo_id": result.RepoID, "graph": result}, nil
}
