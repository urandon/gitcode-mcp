package cache

import (
	"context"
	"testing"
	"time"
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

func TestSourceGraphNodesExposeTimestampsAndDigestCoversThem(t *testing.T) {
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
	created := time.Date(2026, 11, 2, 3, 4, 5, 600000000, time.UTC)
	updated := time.Date(2026, 12, 4, 5, 6, 7, 800000000, time.UTC)
	if err := store.UpsertSourceGraph(ctx, SourceGraph{
		Source: Source{RepoID: repo, ID: "ISSUE-1", Kind: "issue", Path: "issues/1.md", Title: "Timeline", Status: "open", ContentHash: "timeline", CreatedAt: created, UpdatedAt: updated},
	}); err != nil {
		t.Fatal(err)
	}
	nodes, err := store.ListSourceGraphNodes(ctx, SourceGraphNodeFilter{RepoID: repo})
	if err != nil || len(nodes) != 1 {
		t.Fatalf("timeline nodes: %+v %v", nodes, err)
	}
	if nodes[0].CreatedAt != created.Format(time.RFC3339Nano) || nodes[0].UpdatedAt != updated.Format(time.RFC3339Nano) {
		t.Fatalf("graph node timestamps = %q / %q", nodes[0].CreatedAt, nodes[0].UpdatedAt)
	}
	parts, err := store.BeginSourceGraphRead(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before, err := parts.SourceGraphDigest(ctx, repo)
	_ = parts.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []struct {
		column string
		value  time.Time
	}{
		{"updated_at", updated.Add(time.Minute)},
		{"created_at", created.Add(-time.Minute)},
	} {
		if _, err := store.db.ExecContext(ctx, `UPDATE sources SET `+statement.column+` = ? WHERE repo_id = ? AND id = 'ISSUE-1'`, statement.value.Format(time.RFC3339Nano), repo); err != nil {
			t.Fatal(err)
		}
		parts, err := store.BeginSourceGraphRead(ctx)
		if err != nil {
			t.Fatal(err)
		}
		after, err := parts.SourceGraphDigest(ctx, repo)
		_ = parts.Close()
		if err != nil {
			t.Fatal(err)
		}
		if after == before {
			t.Fatalf("%s-only timestamp change did not change the graph revision", statement.column)
		}
		before = after
	}
}
