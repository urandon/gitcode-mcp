package cache

import (
	"context"
	"testing"
)

func TestSourceGraphPreservesStructuralLinksOnCompatibleOldSchema(t *testing.T) {
	ctx := context.Background()
	store, err := NewInMemorySQLiteStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const repo = "fixture"
	if err := store.AddRepository(ctx, RepositoryBinding{RepoID: repo, Owner: "example", Name: "fixture"}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSourceGraph(ctx, SourceGraph{
		Source:     Source{RepoID: repo, ID: "ISSUE-1", Kind: "issue", Path: "issues/1.md", Title: "Target", ContentHash: "target"},
		Identities: []Identity{{AliasType: "issue", Alias: "1"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSourceGraph(ctx, SourceGraph{
		Source: Source{RepoID: repo, ID: "PRCOMMENT-1", Kind: "pr_comment", Path: "pr-comments/1.md", Title: "Source", Body: "see #1", ContentHash: "source"},
		Links:  []Link{{TargetID: "ISSUE-1", Kind: "parent", Text: "parent"}},
	}); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"DROP VIEW resolved_source_mentions", "DROP TRIGGER source_mentions_delete", "DROP TRIGGER source_mentions_kind_change",
		"DROP TABLE source_mentions", "DROP TABLE source_mention_projection", "DROP TABLE source_mention_backfill", "UPDATE schema_version SET version=21",
	} {
		if _, err := store.db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	counts, err := store.GetSourceGraphCounts(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Nodes != 2 || counts.Edges != 1 || counts.MentionBackfill != "schema_unavailable" {
		t.Fatalf("old cache structural graph counts: %+v", counts)
	}
	edges, err := store.ListSourceGraphEdges(ctx, SourceGraphEdgeFilter{RepoID: repo, Limit: 10})
	if err != nil || len(edges) != 1 || edges[0].SourceID != "PRCOMMENT-1" || edges[0].EdgeType != "parent" || edges[0].Origin != RelationshipStoredLink {
		t.Fatalf("old cache structural graph edges: %+v %v", edges, err)
	}
	digest, err := store.SourceGraphDigest(ctx, repo)
	if err != nil || digest == "" {
		t.Fatalf("old cache graph digest: %q %v", digest, err)
	}
}
