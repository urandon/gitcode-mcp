package mcp

import (
	"strings"
	"testing"

	"gitcode-mcp/internal/service"
)

func TestSourceRelationshipsReadOnlyMCPShowsEmptyCoverage(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	handler := NewRPCHandlerWithToolAccess(service.New(store), ToolAccessRead)
	wire := readDiscoveryResult(t, handler, "source_relationships",
		`{"repo_id":"fixture-a","target_id":"ISSUE-42","edge_type":"mention","source_kind":"pr_comment"}`)
	var page service.SourceRelationshipsResult
	decodeStructured(t, wire, &page)
	if len(page.Relationships) != 0 || page.Coverage.Mentions.BackfillState != "not_started" ||
		page.HasMore || page.PageScope != "cached_matches" {
		t.Fatalf("read-only response should distinguish empty cached results and backfill: %+v", page)
	}
	if len(wire.Content) != 1 || !strings.Contains(wire.Content[0].Text, "No matching cached relationships") ||
		!strings.Contains(wire.Content[0].Text, "mention_backfill=not_started") {
		t.Fatal("text-only agents must see the same boundaries")
	}
}
