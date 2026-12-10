package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/gitcode"
)

func TestSourceRelationshipsMixedEvidenceAndBoundedContinuation(t *testing.T) {
	ctx := context.Background()
	store := detailStore(t)
	const target = "ISSUE-42"
	if err := store.UpsertSourceGraph(ctx, cache.SourceGraph{
		Source:     cache.Source{RepoID: detailRepo, ID: target, Kind: "issue", Path: "issues/42.md"},
		Identities: []cache.Identity{{AliasType: "issue", Alias: "42"}},
	}); err != nil {
		t.Fatal(err)
	}
	for _, spec := range []struct {
		kind  string
		count int
		body  string
	}{{"issue_comment", 150, ""}, {"pr_comment", 103, "#42 #042"}} {
		for i := spec.count; i >= 1; i-- {
			id := fmt.Sprintf("%s-%03d", spec.kind, i)
			links := []cache.Link{
				{TargetID: target, Kind: "parent", Text: "first label"},
				{TargetID: target, Kind: "parent", Text: "duplicate label"},
			}
			if i == 1 && spec.kind == "pr_comment" {
				links = append(links, cache.Link{TargetID: target, Kind: "reference"}, cache.Link{TargetID: target, Kind: "provider_relation"}, cache.Link{TargetID: target, Kind: "mention"})
			}
			if err := store.UpsertSourceGraph(ctx, cache.SourceGraph{
				Source: cache.Source{RepoID: detailRepo, ID: id, Kind: spec.kind, Path: id + ".md", Body: spec.body, ContentHash: "raw-fixture-revision"},
				Links:  links,
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Any old full body hydration or provider call is a test failure.
	svc := NewWithClient(noDetailExpansion{store}, struct{ gitcode.Client }{})
	for _, remaining := range []int{0, 100, 101, 103} {
		req := SourceRelationshipsRequest{RepoID: detailRepo, TargetID: target,
			EdgeType: "mention", Origin: cache.RelationshipExtractedText, SourceKind: "pr_comment", Limit: 100, Offset: 103 - remaining}
		page, err := svc.GetSourceRelationships(ctx, req)
		if err != nil || len(page.Relationships) != min(100, remaining) {
			t.Fatalf("filtered page with %d remaining: %d rows, %v", remaining, len(page.Relationships), err)
		}
		assertSourceContinuation(t, page.SourcePageContinuation, remaining, req.Offset, 100, pageScopeCache)
		if page.Coverage.Mentions.BackfillState != "not_started" || page.Coverage.Mentions.TargetLocator != "resolved" {
			t.Fatalf("coverage must be independent of matches: %+v", page.Coverage.Mentions)
		}
		for i, edge := range page.Relationships {
			if edge.SourceID != fmt.Sprintf("pr_comment-%03d", req.Offset+i+1) || edge.TargetID != target || edge.SourceKind != "pr_comment" ||
				edge.EdgeType != "mention" || edge.Origin != cache.RelationshipExtractedText ||
				edge.Evidence.Kind != "body_mention" || !strings.HasPrefix(edge.Evidence.SourceRevisionFingerprint, "sha256:") {
				t.Fatalf("wrong relationship grain, order or evidence: %+v", edge)
			}
		}
		if strings.Contains(page.Text(), "raw-fixture-revision") || remaining == 0 && !strings.Contains(page.Text(), "No matching cached relationships") {
			t.Fatal("text should explain emptiness and omit raw revision")
		}
	}
	for _, rem := range []int{100, 101} {
		req := SourceRelationshipsRequest{RepoID: detailRepo, TargetID: target, EdgeType: "parent", Limit: 100, Offset: 253 - rem}
		page, err := svc.GetSourceRelationships(ctx, req)
		if err != nil || len(page.Relationships) != 100 || page.Coverage.Mentions.BackfillState != "not_applicable" {
			t.Fatalf("hundreds of parent edges: size=%d err=%v coverage=%+v", len(page.Relationships), err, page.Coverage)
		}
		assertSourceContinuation(t, page.SourcePageContinuation, rem, req.Offset, 100, pageScopeCache)
	}
	mixed, err := svc.GetSourceRelationships(ctx, SourceRelationshipsRequest{RepoID: detailRepo, TargetID: target, SourceKind: "pr_comment", Limit: 3})
	if err != nil || len(mixed.Relationships) != 3 || mixed.Relationships[0].EdgeType != "mention" ||
		mixed.Relationships[1].EdgeType != "parent" || mixed.Relationships[2].EdgeType != "reference" {
		t.Fatalf("parent and mention on one source must stay distinct: %+v %v", mixed.Relationships, err)
	}
	for _, query := range []SourceRelationshipsRequest{
		{Origin: cache.RelationshipProviderConfirmed}, {EdgeType: "provider_relation"},
		{EdgeType: "mention", Origin: cache.RelationshipStoredLink}, {EdgeType: "mention", SourceKind: "issue_comment"},
	} {
		query.RepoID, query.TargetID = detailRepo, target
		page, err := svc.GetSourceRelationships(ctx, query)
		if err != nil || len(page.Relationships) != 0 || page.Coverage.ProviderRelations != "not_ingested" ||
			!strings.Contains(page.Text(), "provider_relations=not_ingested") {
			t.Fatalf("wrong-origin edges must not be inferred: %+v %v", page, err)
		}
	}
	var missing ErrNotFound
	if _, err := svc.GetSourceRelationships(ctx, SourceRelationshipsRequest{RepoID: detailRepo, TargetID: "issue:42"}); !errors.As(err, &missing) {
		t.Fatalf("lookup should require an exact cached stable ID, got %v", err)
	}
}
