package service

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"gitcode-mcp/internal/cache"
)

func seedSourceGraphFixture(t *testing.T, store *cache.SQLiteStore) {
	t.Helper()
	ctx := context.Background()
	add := func(graph cache.SourceGraph) {
		t.Helper()
		if graph.Source.CreatedAt.IsZero() {
			graph.Source.CreatedAt = time.Date(2026, 11, 2, 3, 4, 5, 0, time.UTC)
		}
		if graph.Source.UpdatedAt.IsZero() {
			graph.Source.UpdatedAt = time.Date(2026, 12, 4, 5, 6, 7, 0, time.UTC)
		}
		if err := store.UpsertSourceGraph(ctx, graph); err != nil {
			t.Fatal(err)
		}
	}
	add(cache.SourceGraph{
		Source:     cache.Source{RepoID: detailRepo, ID: "ISSUE-42", Kind: "issue", Path: "issues/42.md", Title: "Graph root", Status: "open", Body: "#42", ContentHash: "hash-graph-root"},
		Identities: []cache.Identity{{AliasType: "issue", Alias: "42"}},
	})
	add(cache.SourceGraph{
		Source: cache.Source{RepoID: detailRepo, ID: "MILESTONE-1", Kind: "milestone", Path: "milestones/1.md", Title: "Graph milestone", Status: "open", ContentHash: "hash-graph-milestone"},
	})
	add(cache.SourceGraph{
		Source: cache.Source{RepoID: detailRepo, ID: "ISSUE-43", Kind: "issue", Path: "issues/43.md", Title: "Graph child", Status: "open", Body: "See #42.", ContentHash: "hash-graph-child"},
		Links:  []cache.Link{{TargetID: "MILESTONE-1", Kind: "milestone", Text: "parent"}},
	})
	add(cache.SourceGraph{
		Source: cache.Source{RepoID: detailRepo, ID: "ISSUE-42-COMMENT-1", Kind: "issue_comment", Path: "issues/42/comments/1.md", Title: "Graph reply", Status: "open", Body: "Follow-up #42", ContentHash: "hash-graph-reply"},
		Links: []cache.Link{
			{TargetID: "ISSUE-42", Kind: "parent", Text: "first"},
			{TargetID: "ISSUE-42", Kind: "parent", Text: "duplicate"},
			{TargetID: "ISSUE-42", Kind: "reference", Text: "ref"},
			{TargetID: "ISSUE-42", Kind: "mention", Text: "must not impersonate"},
			{TargetID: "ISSUE-42", Kind: "provider_relation", Text: "must not impersonate"},
		},
	})
}

func TestSourceGraphSnapshotParityAndBoundedPages(t *testing.T) {
	ctx := context.Background()
	store := detailStore(t)
	seedSourceGraphFixture(t, store)
	svc := boundedFixtureService(store)

	snapshot, err := svc.ReadSourceGraph(ctx, SourceGraphRequest{RepoID: detailRepo})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.State != "ready" || snapshot.Mode != "snapshot" || snapshot.SchemaVersion != "gitcode-mcp.source-graph.v1" {
		t.Fatalf("unexpected snapshot envelope: %+v", snapshot)
	}
	if snapshot.Counts.Nodes != 4 || snapshot.Counts.Edges != 6 || snapshot.Counts.SelfMentions != 1 || len(snapshot.Nodes) != 4 || len(snapshot.Edges) != 6 {
		t.Fatalf("unexpected graph counts: %+v, nodes=%d edges=%d", snapshot.Counts, len(snapshot.Nodes), len(snapshot.Edges))
	}
	for _, node := range snapshot.Nodes {
		if node.CreatedAt != "2026-11-02T03:04:05Z" || node.UpdatedAt != "2026-12-04T05:06:07Z" {
			t.Fatalf("snapshot node must carry creation and update timestamps: %+v", node)
		}
	}
	if len(snapshot.Counts.EdgesByType) != 4 || snapshot.Counts.EdgesByType[0].Name != "mention" || snapshot.Counts.EdgesByType[0].Count != 3 {
		t.Fatalf("typed edge counts must preserve mention separately: %+v", snapshot.Counts.EdgesByType)
	}
	if len(snapshot.Counts.EdgesByOrigin) != 2 || snapshot.Counts.EdgesByOrigin[1].Name != "stored_link" {
		t.Fatalf("origin counts must preserve evidence kind: %+v", snapshot.Counts.EdgesByOrigin)
	}
	if snapshot.Revision == "" || snapshot.Limits.NodePageMax != MaxSourceGraphNodeLimit || snapshot.Limits.SnapshotNodeLimit != SourceGraphSnapshotNodeCap {
		t.Fatalf("snapshot must explicitly expose its revision and limits: %+v", snapshot)
	}
	relationshipSet := map[string]bool{}
	for _, node := range snapshot.Nodes {
		for offset := 0; ; {
			page, err := svc.GetSourceRelationships(ctx, SourceRelationshipsRequest{RepoID: detailRepo, TargetID: node.ID, Limit: 100, Offset: offset})
			if err != nil {
				t.Fatal(err)
			}
			for _, edge := range page.Relationships {
				relationshipSet[edge.SourceID+"\x00"+edge.TargetID+"\x00"+edge.EdgeType+"\x00"+edge.Origin] = true
			}
			if !page.HasMore {
				break
			}
			offset = *page.NextOffset
		}
	}
	if len(relationshipSet) != len(snapshot.Edges) {
		t.Fatalf("graph edge set differs from target-scoped relationship contract: %d != %d", len(relationshipSet), len(snapshot.Edges))
	}
	for _, edge := range snapshot.Edges {
		if !relationshipSet[edge.SourceID+"\x00"+edge.TargetID+"\x00"+edge.EdgeType+"\x00"+edge.Origin] {
			t.Fatalf("graph edge missing from target-scoped relationship contract: %+v", edge)
		}
	}
	for _, edge := range snapshot.Edges {
		if edge.EdgeType == "provider_relation" || (edge.Origin == cache.RelationshipStoredLink && (edge.EdgeType == "mention" || edge.EdgeType == "provider_relation")) {
			t.Fatalf("reserved link kind leaked into typed graph: %+v", edge)
		}
	}

	nodes, err := svc.ReadSourceGraph(ctx, SourceGraphRequest{RepoID: detailRepo, Mode: "nodes", Kind: "issue", Query: "root"})
	if err != nil || nodes.State != "ready" || len(nodes.Nodes) != 1 || nodes.Nodes[0].ID != "ISSUE-42" || nodes.Matched != 1 {
		t.Fatalf("node search/filter mismatch: %+v %v", nodes, err)
	}
	if nodes.Nodes[0].CreatedAt == "" || nodes.Nodes[0].UpdatedAt == "" {
		t.Fatalf("node page must carry timeline timestamps: %+v", nodes.Nodes[0])
	}
	page, err := svc.ReadSourceGraph(ctx, SourceGraphRequest{RepoID: detailRepo, Mode: "edges", EdgeType: "parent", Origin: cache.RelationshipStoredLink, SourceKind: "issue_comment"})
	if err != nil || page.State != "ready" || len(page.Edges) != 1 || page.Matched != 1 || page.Edges[0].TargetID != "ISSUE-42" {
		t.Fatalf("edge filter did not preserve typed relationship semantics: %+v %v", page, err)
	}

	seenNodes := map[string]bool{}
	cursor := ""
	for {
		page, err := svc.ReadSourceGraph(ctx, SourceGraphRequest{RepoID: detailRepo, Mode: "nodes", Limit: 1, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range page.Nodes {
			if seenNodes[node.ID] {
				t.Fatalf("node cursor repeated %q", node.ID)
			}
			seenNodes[node.ID] = true
		}
		if page.NextCursor == "" {
			break
		}
		if len(page.Nodes) != 1 || page.State != "partial" {
			t.Fatalf("bounded node page was not partial and exact: %+v", page)
		}
		cursor = page.NextCursor
	}
	if len(seenNodes) != len(snapshot.Nodes) {
		t.Fatalf("node cursor walk returned %d of %d", len(seenNodes), len(snapshot.Nodes))
	}

	var walked []cache.SourceGraphEdge
	cursor = ""
	for {
		page, err := svc.ReadSourceGraph(ctx, SourceGraphRequest{RepoID: detailRepo, Mode: "edges", Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		walked = append(walked, page.Edges...)
		if page.NextCursor == "" {
			break
		}
		if len(page.Edges) != 2 || page.State != "partial" {
			t.Fatalf("bounded edge page was not partial and exact: %+v", page)
		}
		cursor = page.NextCursor
	}
	key := func(edge cache.SourceGraphEdge) string {
		return edge.SourceID + "\x00" + edge.TargetID + "\x00" + edge.EdgeType + "\x00" + edge.Origin
	}
	want := make([]string, 0, len(snapshot.Edges))
	got := make([]string, 0, len(walked))
	for _, edge := range snapshot.Edges {
		want = append(want, key(edge))
	}
	for _, edge := range walked {
		got = append(got, key(edge))
	}
	sort.Strings(want)
	sort.Strings(got)
	if len(got) != len(want) {
		t.Fatalf("edge cursor walk returned %d of %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("edge cursor walk differs at %d: %q != %q", i, got[i], want[i])
		}
	}

	first, err := svc.ReadSourceGraph(ctx, SourceGraphRequest{RepoID: detailRepo, Mode: "nodes", Limit: 1})
	if err != nil || first.NextCursor == "" {
		t.Fatalf("cannot acquire continuation: %+v %v", first, err)
	}
	var invalid ErrInvalidQuery
	if _, err := svc.ReadSourceGraph(ctx, SourceGraphRequest{RepoID: detailRepo, Mode: "edges", Limit: 1, Cursor: first.NextCursor}); !errors.As(err, &invalid) || invalid.Field != "cursor" {
		t.Fatalf("a node cursor must not be accepted for an edge page: %v", err)
	}
	if _, err := svc.ReadSourceGraph(ctx, SourceGraphRequest{RepoID: detailRepo, Mode: "nodes", Kind: "issue_comment", Limit: 1, Cursor: first.NextCursor}); !errors.As(err, &invalid) || invalid.Field != "cursor" {
		t.Fatalf("a cursor must be bound to its filters: %v", err)
	}
	if err := store.UpsertSource(ctx, cache.Source{RepoID: detailRepo, ID: "ISSUE-44", Kind: "issue", Path: "issues/44.md", Title: "New revision", ContentHash: "hash-graph-new"}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.ReadSourceGraph(ctx, SourceGraphRequest{RepoID: detailRepo, Mode: "nodes", Limit: 1, Cursor: first.NextCursor})
	if !errors.As(err, &invalid) || invalid.Field != "cursor" {
		t.Fatalf("superseded cursor must fail closed, got %v", err)
	}
	for _, request := range []SourceGraphRequest{
		{RepoID: detailRepo, Mode: "nodes", Limit: MaxSourceGraphNodeLimit + 1},
		{RepoID: detailRepo, Mode: "edges", Limit: MaxSourceGraphEdgeLimit + 1},
		{RepoID: detailRepo, Mode: "snapshot", Limit: 1},
		{RepoID: detailRepo, Mode: "not-a-mode"},
		{RepoID: detailRepo, Mode: "nodes", Kind: "NOT-A-KIND"},
		{RepoID: detailRepo, Mode: "edges", Origin: "provider_confirmed_guess"},
		{RepoID: detailRepo, Mode: "nodes", Query: strings.Repeat("x", 257)},
	} {
		_, err := svc.ReadSourceGraph(ctx, request)
		if !errors.As(err, &invalid) {
			t.Fatalf("invalid graph request must fail closed: %+v => %v", request, err)
		}
	}
	if !sourceGraphSnapshotFits(cache.SourceGraphCounts{Nodes: SourceGraphSnapshotNodeCap, Edges: SourceGraphSnapshotEdgeCap}) ||
		sourceGraphSnapshotFits(cache.SourceGraphCounts{Nodes: SourceGraphSnapshotNodeCap + 1, Edges: 1}) {
		t.Fatal("snapshot cap boundary is wrong")
	}
}

func TestSourceGraphRevisionIncludesGraphVisibleMetadata(t *testing.T) {
	ctx := context.Background()
	store := detailStore(t)
	seedSourceGraphFixture(t, store)
	// Use the real SQLite store here so graph reads exercise the read
	// transaction and content-derived digest rather than the test wrapper.
	svc := New(store)
	first, err := svc.ReadSourceGraph(ctx, SourceGraphRequest{RepoID: detailRepo, Mode: "nodes", Kind: "issue", Limit: 1})
	if err != nil || first.NextCursor == "" {
		t.Fatalf("cannot acquire continuation: %+v %v", first, err)
	}
	beforeState, err := store.GetRepoContentState(ctx, detailRepo)
	if err != nil {
		t.Fatal(err)
	}
	source, err := store.GetSourceScoped(ctx, detailRepo, "ISSUE-42")
	if err != nil {
		t.Fatal(err)
	}
	source.Title = "Renamed without changing content"
	if err := store.UpsertSource(ctx, source); err != nil {
		t.Fatal(err)
	}
	afterState, err := store.GetRepoContentState(ctx, detailRepo)
	if err != nil {
		t.Fatal(err)
	}
	if beforeState.ContentGeneration != afterState.ContentGeneration {
		t.Fatalf("fixture did not preserve content generation across metadata-only change: %d -> %d", beforeState.ContentGeneration, afterState.ContentGeneration)
	}
	_, err = svc.ReadSourceGraph(ctx, SourceGraphRequest{RepoID: detailRepo, Mode: "nodes", Kind: "issue", Limit: 1, Cursor: first.NextCursor})
	var invalid ErrInvalidQuery
	if !errors.As(err, &invalid) || invalid.Field != "cursor" {
		t.Fatalf("metadata-only graph change must invalidate the old cursor: %v", err)
	}
	second, err := svc.ReadSourceGraph(ctx, SourceGraphRequest{RepoID: detailRepo, Mode: "nodes", Kind: "issue", Limit: 1})
	if err != nil || second.Revision == first.Revision {
		t.Fatalf("metadata-only graph change must change the revision: first=%q second=%q err=%v", first.Revision, second.Revision, err)
	}
}

type cappedSourceGraphStore struct {
	cache.Store
	counts cache.SourceGraphCounts
}

func (s cappedSourceGraphStore) GetSourceGraphCounts(context.Context, string) (cache.SourceGraphCounts, error) {
	return s.counts, nil
}

func (s cappedSourceGraphStore) ListSourceGraphNodes(context.Context, cache.SourceGraphNodeFilter) ([]cache.SourceGraphNode, error) {
	panic("snapshot cap must be enforced before scanning nodes")
}

func (s cappedSourceGraphStore) ListSourceGraphEdges(context.Context, cache.SourceGraphEdgeFilter) ([]cache.SourceGraphEdge, error) {
	panic("snapshot cap must be enforced before scanning edges")
}

func TestSourceGraphSnapshotCapStopsBeforeAScan(t *testing.T) {
	ctx := context.Background()
	base := detailStore(t)
	for _, counts := range []cache.SourceGraphCounts{
		{Nodes: SourceGraphSnapshotNodeCap + 1},
		{Nodes: 1, Edges: SourceGraphSnapshotEdgeCap + 1},
	} {
		counts.NodesByKind = []cache.SourceGraphFacet{}
		counts.EdgesByType = []cache.SourceGraphFacet{}
		counts.EdgesByOrigin = []cache.SourceGraphFacet{}
		svc := boundedFixtureService(cappedSourceGraphStore{Store: base, counts: counts})
		result, err := svc.ReadSourceGraph(ctx, SourceGraphRequest{RepoID: detailRepo})
		if err != nil {
			t.Fatal(err)
		}
		if result.State != "too_large" || len(result.Nodes) != 0 || len(result.Edges) != 0 {
			t.Fatalf("over-cap snapshot must stop before returning rows: %+v", result)
		}
		if result.Counts.Nodes != counts.Nodes || result.Counts.Edges != counts.Edges ||
			result.Limits.SnapshotNodeLimit != SourceGraphSnapshotNodeCap || result.Limits.SnapshotEdgeLimit != SourceGraphSnapshotEdgeCap {
			t.Fatalf("too_large must carry truthful counts and limits: %+v", result)
		}
	}
}
