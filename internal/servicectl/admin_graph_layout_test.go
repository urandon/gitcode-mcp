package servicectl

import (
	"context"
	"errors"
	"testing"

	"gitcode-mcp/internal/adminhttp"
	"gitcode-mcp/internal/graphlayout"
)

func TestAdminSourceGraphLayoutRunsInDaemon(t *testing.T) {
	manager := newTestManager(t, "darwin")
	jobs := NewJobManager("")
	controls := NewAdminControlManager(manager, NewMaintenanceManager(manager, jobs, ""), jobs, NewAdminControlReceiptManager(""))
	got, err := controls.LayoutSourceGraph(context.Background(), adminhttp.SourceGraphLayoutRequest{
		CacheRef: "cache-a", RepoID: "owner/repo", Cell: 42,
		Nodes: []graphlayout.Node{{ID: "a", X: 0, Y: 0}, {ID: "b", X: 10, Y: 0}},
		Edges: []graphlayout.Edge{{SourceID: "a", TargetID: "b", Weight: 2}},
	})
	if err != nil {
		t.Fatal(err)
	}
	layout, ok := got.(map[string]any)["layout"].(graphlayout.Result)
	if !ok || layout.Columns != 2 || layout.Rows != 1 || len(layout.Nodes) != 2 {
		t.Fatalf("layout result=%#v", got)
	}
	_, err = controls.LayoutSourceGraph(context.Background(), adminhttp.SourceGraphLayoutRequest{
		CacheRef: "cache-a", RepoID: "owner/repo",
		Nodes: []graphlayout.Node{{ID: "a", X: 0, Y: 0}, {ID: "a", X: 1, Y: 1}},
	})
	var invalid adminhttp.ControlError
	if !errors.As(err, &invalid) || invalid.Code != "invalid_layout_input" || invalid.Status != 400 {
		t.Fatalf("invalid layout must be a typed Admin error, got %T %v", err, err)
	}
	_, err = controls.LayoutSourceGraph(context.Background(), adminhttp.SourceGraphLayoutRequest{
		CacheRef: "cache-a", RepoID: "owner/repo",
		Nodes: make([]graphlayout.Node, edaLayoutNodeLimit+1),
	})
	if !errors.As(err, &invalid) || invalid.Code != "layout_too_large" || invalid.Status != 400 {
		t.Fatalf("over-limit layout must be a typed Admin error, got %T %v", err, err)
	}
}
