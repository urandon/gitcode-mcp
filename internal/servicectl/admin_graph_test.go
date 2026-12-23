package servicectl

import (
	"context"
	"errors"
	"testing"

	"gitcode-mcp/internal/adminhttp"
	"gitcode-mcp/internal/service"
)

func TestAdminSourceGraphUsesTheSharedBoundedReadOnlyContract(t *testing.T) {
	ctx := context.Background()
	path, cacheRef := seedAdminSearchCache(t, ctx)
	manager := newTestManager(t, "darwin")
	manager.AdminCachePath = path
	jobs := NewJobManager("")
	controls := NewAdminControlManager(manager, NewMaintenanceManager(manager, jobs, ""), jobs, NewAdminControlReceiptManager(""))

	got, err := controls.QuerySourceGraph(ctx, adminhttp.SourceGraphQueryRequest{CacheRef: cacheRef, RepoID: "owner/repo", Mode: "snapshot"})
	if err != nil {
		t.Fatal(err)
	}
	outer, ok := got.(map[string]any)
	if !ok {
		t.Fatalf("graph result envelope type=%T", got)
	}
	graph, ok := outer["graph"].(service.SourceGraphResult)
	if !ok || graph.State != "ready" || graph.Counts.Nodes != 1 || graph.Counts.Edges != 0 || graph.RepoID != "owner/repo" {
		t.Fatalf("graph result=%#v", got)
	}
	if graph.Limits.NodePageMax != service.MaxSourceGraphNodeLimit || graph.Limits.EdgePageMax != service.MaxSourceGraphEdgeLimit || graph.Limits.SnapshotNodeLimit != service.SourceGraphSnapshotNodeCap {
		t.Fatalf("graph limits were not exposed: %+v", graph.Limits)
	}
	page, err := controls.QuerySourceGraph(ctx, adminhttp.SourceGraphQueryRequest{CacheRef: cacheRef, RepoID: "owner/repo", Mode: "nodes", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if pageGraph := page.(map[string]any)["graph"].(service.SourceGraphResult); pageGraph.Limit != 1 || len(pageGraph.Nodes) != 1 || pageGraph.Nodes[0].ID != "ISSUE-1" {
		t.Fatalf("bounded node page=%+v", pageGraph)
	}
	_, err = controls.QuerySourceGraph(ctx, adminhttp.SourceGraphQueryRequest{CacheRef: cacheRef, RepoID: "owner/repo", Mode: "nodes", Limit: service.MaxSourceGraphNodeLimit + 1})
	var invalid adminhttp.ControlError
	if !errors.As(err, &invalid) || invalid.Code != "invalid_query" || invalid.Status != 400 {
		t.Fatalf("invalid graph limit must be a typed Admin query error, got %T %v", err, err)
	}
	if len(jobs.List()) != 0 {
		t.Fatalf("graph read enqueued work: %+v", jobs.List())
	}
}
