package cache

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestIncomingRelationshipsUsesBothReverseIndexes(t *testing.T) {
	ctx := context.Background()
	store, err := NewInMemorySQLiteStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	query, args := incomingRelationshipsSQL(RelationshipQuery{
		RepoID: "fixture", TargetID: "ISSUE-42", Limit: 101, SourceKind: "pr_comment",
	}, "issue", true, true)
	rows, err := store.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(&plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, needle := range []string{
		"idx_links_target (repo_id=? AND target_id=?)",
		"idx_source_mentions_target (repo_id=? AND target_kind=? AND target_number=?)",
		"idx_identity_source (repo_id=? AND source_id=?)",
	} {
		if !strings.Contains(plan.String(), needle) {
			t.Errorf("missing reverse probe %q:\n%s", needle, plan.String())
		}
	}
}

func TestIncomingRelationshipsResolvesCanonicalAliasesWithoutDuplicatingKeys(t *testing.T) {
	ctx := context.Background()
	store, err := NewInMemorySQLiteStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	seed := func(repo, id, kind, body string, aliases ...Identity) {
		t.Helper()
		if err := store.UpsertSourceGraph(ctx, SourceGraph{Source: Source{RepoID: repo, ID: id, Kind: kind, Body: body, Path: id + ".md"}, Identities: aliases}); err != nil {
			t.Fatal(err)
		}
	}
	for _, repo := range []string{"fixture", "other"} {
		if err := store.AddRepository(ctx, RepositoryBinding{RepoID: repo, Owner: "example", Name: repo}); err != nil {
			t.Fatal(err)
		}
		seed(repo, "LEGACY-TARGET", "issue", "",
			Identity{AliasType: "issue", Alias: "42"}, Identity{AliasType: "issues", Alias: "42"},
			Identity{AliasType: "issues", Alias: "43"}, Identity{AliasType: "gitcode_issue_id", Alias: "9000"},
			Identity{AliasType: "issue", Alias: "090"}, Identity{AliasType: "issue", Alias: "9223372036854775808"})
		seed(repo, "PR-42", "pull_request", "", Identity{AliasType: "pull_request", Alias: "42"})
	}
	seed("fixture", "PRCOMMENT-1", "pr_comment", "#42 #43 !42 #9000")
	seed("fixture", "PRCOMMENT-2", "pr_comment", "#90 #9000 #9223372036854775807")
	seed("other", "PRCOMMENT-OTHER", "pr_comment", "#42 #43")
	q := RelationshipQuery{RepoID: "fixture", TargetID: "LEGACY-TARGET", Origin: RelationshipExtractedText, Limit: 20}
	first, err := store.ListIncomingRelationships(ctx, q)
	if err != nil || len(first.Edges) != 1 || first.Edges[0].SourceID != "PRCOMMENT-1" || first.Mentions.TargetLocator != "resolved" {
		t.Fatalf("canonical/legacy aliases should resolve one edge and exclude foreign and provider aliases: %+v %v", first, err)
	}
	seed("fixture", "CONFLICT-1", "issue", "", Identity{AliasType: "issues", Alias: "42"}, Identity{AliasType: "issue", Alias: "43"})
	conflict, err := store.ListIncomingRelationships(ctx, q)
	if err != nil || len(conflict.Edges) != 0 || conflict.Mentions.TargetLocator != "no_resolvable_number" {
		t.Fatalf("conflicting issue aliases must remain unresolved: %+v %v", conflict, err)
	}
	q.TargetID = "PR-42"
	pr, err := store.ListIncomingRelationships(ctx, q)
	if err != nil || len(pr.Edges) != 1 || pr.Edges[0].SourceID != "PRCOMMENT-1" {
		t.Fatalf("same-number PR should not be affected by the issue conflict: %+v %v", pr, err)
	}
}

func TestIncomingRelationshipsCoverageAndOrphanExclusion(t *testing.T) {
	ctx := context.Background()
	store, err := NewSQLiteStore(ctx, filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const repo = "fixture"
	if err := store.AddRepository(ctx, RepositoryBinding{RepoID: repo, Owner: "example", Name: repo}); err != nil {
		t.Fatal(err)
	}
	seed := func(id, kind string, aliases ...Identity) {
		t.Helper()
		if err := store.UpsertSourceGraph(ctx, SourceGraph{Source: Source{RepoID: repo, ID: id, Kind: kind, Path: id + ".md"}, Identities: aliases}); err != nil {
			t.Fatal(err)
		}
	}
	seed("ISSUE-42", "issue", Identity{AliasType: "issue", Alias: "42"})
	seed("PRCOMMENT-1", "pr_comment")
	seed("PRCOMMENT-2", "pr_comment")
	for _, id := range []string{"PRCOMMENT-1", "PRCOMMENT-2"} {
		if err := store.UpsertLink(ctx, Link{RepoID: repo, SourceID: id, TargetID: "ISSUE-42", Kind: "parent"}); err != nil {
			t.Fatal(err)
		}
	}
	// Emulate v21 history left unprocessed after migration.
	if _, err := store.db.ExecContext(ctx, `INSERT INTO sources(repo_id,id,kind,path,title,body,status,labels,content_hash,created_at,updated_at)
		VALUES (?, 'A-OLD', 'pr_comment', 'old.md', '', 'ref #42', '', '[]', '', '', '')`, repo); err != nil {
		t.Fatal(err)
	}
	conn, err := store.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `DELETE FROM sources WHERE repo_id=? AND id='PRCOMMENT-1'`, repo); err != nil {
		t.Fatal(err)
	}
	q := RelationshipQuery{RepoID: repo, TargetID: "ISSUE-42", Limit: 1}
	before, err := store.ListIncomingRelationships(ctx, q)
	if err != nil || len(before.Edges) != 1 || before.Edges[0].SourceID != "PRCOMMENT-2" || before.Mentions.BackfillState != "not_started" ||
		before.Mentions.TargetLocator != "resolved" || !before.Mentions.SourceLimitsApply {
		t.Fatalf("orphan consumed page or coverage was invented: %+v %v", before, err)
	}
	var projectionRows int
	if err := store.db.QueryRowContext(ctx, `SELECT count(*) FROM source_mention_projection WHERE repo_id=? AND source_id='A-OLD'`, repo).Scan(&projectionRows); err != nil || projectionRows != 0 {
		t.Fatalf("relationship read parsed/modified historical data: rows=%d %v", projectionRows, err)
	}
	if _, err := store.BackfillMentions(ctx, repo, 1); err != nil {
		t.Fatal(err)
	}
	partial, err := store.ListIncomingRelationships(ctx, q)
	if err != nil || len(partial.Edges) != 1 || partial.Edges[0].SourceID != "A-OLD" || partial.Mentions.BackfillState != "in_progress" ||
		partial.Mentions.BackfillScanned != 1 {
		t.Fatalf("partial coverage should return observed mentions: %+v %v", partial, err)
	}
	if _, err := store.BackfillMentions(ctx, repo, MaxMentionBackfillLimit); err != nil {
		t.Fatal(err)
	}
	complete, err := store.ListIncomingRelationships(ctx, q)
	if err != nil || complete.Mentions.BackfillState != "complete" || !complete.Mentions.SourceLimitsApply {
		t.Fatalf("completed traversal must not imply unbounded coverage: %+v %v", complete, err)
	}
	q.TargetID = "MISSING"
	if _, err := store.ListIncomingRelationships(ctx, q); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing stable target is not an empty page: %v", err)
	}
	// A compatible old cache has structural links but not mention tables.
	for _, stmt := range []string{
		"DROP VIEW resolved_source_mentions", "DROP TRIGGER source_mentions_delete", "DROP TRIGGER source_mentions_kind_change",
		"DROP TABLE source_mentions", "DROP TABLE source_mention_projection", "DROP TABLE source_mention_backfill", "UPDATE schema_version SET version=21",
	} {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	q.TargetID = "ISSUE-42"
	old, err := store.ListIncomingRelationships(ctx, q)
	if err != nil || len(old.Edges) != 1 || old.Edges[0].SourceID != "PRCOMMENT-2" ||
		old.Mentions.BackfillState != "schema_unavailable" || old.Mentions.TargetLocator != "unknown" {
		t.Fatalf("old cache did not preserve structural-only read: %+v %v", old, err)
	}
}
