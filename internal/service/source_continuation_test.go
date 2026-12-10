package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/rag"
)

func assertSourceContinuation(t *testing.T, page SourcePageContinuation, remaining, offset, limit int, scope string) {
	t.Helper()
	more := remaining > limit
	if page.PageScope != scope || page.HasMore != more ||
		(more && (page.NextOffset == nil || *page.NextOffset != offset+limit)) ||
		(!more && page.NextOffset != nil) {
		t.Fatalf("remaining %d at offset %d: unexpected continuation %+v", remaining, offset, page)
	}
}

func TestSourceContinuationBoundaries(t *testing.T) {
	ctx := context.Background()
	store, err := cache.NewInMemorySQLiteStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const repo = "fixture"
	const target = "DOC-001"
	if err := store.AddRepository(ctx, cache.RepositoryBinding{RepoID: repo, Owner: "example", Name: repo}); err != nil {
		t.Fatal(err)
	}
	add := func(id, status string, stamp time.Time) {
		t.Helper()
		if err := store.UpsertSourceGraph(ctx, cache.SourceGraph{Source: cache.Source{
			RepoID: repo, ID: id, Kind: "issue", Path: id + ".md", Title: "replay evidence",
			Status: status, Body: "fixture detail", ContentHash: id, UpdatedAt: stamp,
		}}); err != nil {
			t.Fatal(err)
		}
	}
	add(target, "closed", time.Unix(1, 0).UTC())
	for i := 1; i <= 200; i++ {
		id := fmt.Sprintf("ISSUE-%03d", i)
		// Inverse timestamp order exercises a lexical score tie across pages.
		add(id, "open", time.Unix(int64(201-i), 0).UTC())
		if err := store.UpsertLink(ctx, cache.Link{RepoID: repo, SourceID: id, TargetID: target, Kind: "reference"}); err != nil {
			t.Fatal(err)
		}
	}
	svc := New(store)
	for _, remaining := range []int{0, 99, 100, 101, 200} {
		t.Run(fmt.Sprint(remaining), func(t *testing.T) {
			offset, limit := 200-remaining, 100
			listed, err := svc.ListSources(ctx, ListSourcesRequest{RepoID: repo, Status: "open", Limit: limit, Offset: offset})
			if err != nil || len(listed.Results) != min(remaining, limit) {
				t.Fatalf("list page: %d results, %v", len(listed.Results), err)
			}
			assertSourceContinuation(t, listed.SourcePageContinuation, remaining, offset, limit, pageScopeCache)
			for _, query := range []string{"", "replay"} {
				found, err := svc.SearchSources(ctx, SearchSourcesRequest{RepoID: repo, Query: query, Status: "open", Limit: limit, Offset: offset})
				if err != nil || len(found.Results) != min(remaining, limit) || found.EffectiveMode != SearchModeFullText {
					t.Fatalf("search %q: %d results (mode %q), %v", query, len(found.Results), found.EffectiveMode, err)
				}
				assertSourceContinuation(t, found.SourcePageContinuation, remaining, offset, limit, pageScopeCache)
				if query != "" && remaining != 0 && found.Results[0].ID != fmt.Sprintf("ISSUE-%03d", remaining) {
					t.Fatalf("tied lexical ranking drifted at offset %d: %s", offset, found.Results[0].ID)
				}
			}
			links, err := svc.GetBacklinks(ctx, GetBacklinksRequest{RepoID: repo, ID: target, Limit: limit, Offset: offset})
			if err != nil || len(links.Backlinks) != min(remaining, limit) {
				t.Fatalf("backlink page: %d rows, %v", len(links.Backlinks), err)
			}
			assertSourceContinuation(t, links.SourcePageContinuation, remaining, offset, limit, pageScopeCache)
		})
	}
	huge := int(^uint(0)>>1) - 100
	for _, mode := range []string{SearchModeFullText, SearchModeHybrid} {
		page, err := svc.SearchSources(ctx, SearchSourcesRequest{RepoID: repo, Query: "replay", Mode: mode, Limit: 100, Offset: huge})
		if err != nil || len(page.Results) != 0 {
			t.Fatalf("near overflow search: %v, %d results", err, len(page.Results))
		}
		assertSourceContinuation(t, page.SourcePageContinuation, 0, huge, 100, pageScopeCache)
	}
	page, err := svc.ListSources(ctx, ListSourcesRequest{RepoID: repo, Limit: 100, Offset: huge})
	if err != nil || len(page.Results) != 0 {
		t.Fatalf("near overflow list: %v, %d results", err, len(page.Results))
	}
	assertSourceContinuation(t, page.SourcePageContinuation, 0, huge, 100, pageScopeCache)

	first, err := svc.ListSources(ctx, ListSourcesRequest{RepoID: repo, Status: "open", Limit: 1})
	if err != nil || !first.HasMore {
		t.Fatalf("first page before insertion: %v", err)
	}
	add("ISSUE-000", "open", time.Unix(0, 0).UTC())
	second, err := svc.ListSources(ctx, ListSourcesRequest{RepoID: repo, Status: "open", Limit: 1, Offset: *first.NextOffset})
	if err != nil || len(second.Results) != 1 || first.Results[0].ID != second.Results[0].ID {
		t.Fatal("expected insertion to shift offsets; continuation is not a snapshot")
	}
}

func TestHybridContinuationDescribesFusedSourceWindow(t *testing.T) {
	ctx := context.Background()
	svc := seededService(t, ctx)
	svc.SetRAGSearchProvider(func(_ context.Context, req rag.SearchRequest) (rag.SearchResult, error) {
		if req.TopK != 40 {
			t.Fatalf("unexpected small-page candidate window: %d", req.TopK)
		}
		return rag.SearchResult{
			Status:    rag.RAGSearchStatusReady,
			Namespace: rag.NamespaceStatus{ID: "fixture", Exists: true, Current: true},
			Results: []rag.SearchContext{
				{ChunkID: "a1", SourceID: "DOC-123", Score: rag.ScoreBreakdown{Semantic: .9}},
				{ChunkID: "a2", SourceID: "DOC-123", Score: rag.ScoreBreakdown{Semantic: .8}},
				{ChunkID: "b1", SourceID: "TASK-001", Score: rag.ScoreBreakdown{Semantic: .7}},
			},
		}, nil
	})
	for offset, id := range []string{"DOC-123", "TASK-001"} {
		page, err := svc.SearchSources(ctx, SearchSourcesRequest{RepoID: "fixture-a", Query: "only semantic", Limit: 1, Offset: offset})
		if err != nil || page.EffectiveMode != SearchModeHybrid || len(page.Results) != 1 || page.Results[0].ID != id {
			t.Fatalf("unexpected hybrid page at %d: %+v, %v", offset, page, err)
		}
		assertSourceContinuation(t, page.SourcePageContinuation, 2-offset, offset, 1, pageScopeHybrid)
	}
}
