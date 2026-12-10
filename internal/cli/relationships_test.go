package cli

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/service"
)

func TestSourceRelationshipsReadsOlderSchemaWithoutUpgradingIt(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cache.db")
	store, err := cache.NewSQLiteStore(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	const repo = "fixture"
	if err := store.AddRepository(ctx, cache.RepositoryBinding{RepoID: repo, Owner: "example", Name: "fixture"}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSource(ctx, cache.Source{RepoID: repo, ID: "ISSUE-42", Kind: "issue", Path: "issues/42.md"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `UPDATE schema_version SET version=21`); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := Execute([]string{"relationships", "ISSUE-42", "--repo", repo, "--cache-path", path, "--format", "json"}, &out, &stderr); code != 0 {
		t.Fatalf("compatible older cache CLI read failed: %s", stderr.String())
	}
	var page service.SourceRelationshipsResult
	if err := json.Unmarshal(out.Bytes(), &page); err != nil || page.Coverage.Mentions.BackfillState != "schema_unavailable" || page.HasMore {
		t.Fatalf("older-cache coverage: %s %v", out.String(), err)
	}
	var version int
	if err := db.QueryRowContext(ctx, `SELECT version FROM schema_version`).Scan(&version); err != nil || version != 21 {
		t.Fatalf("CLI read must not mutate schema: version=%d err=%v", version, err)
	}
	missing := filepath.Join(t.TempDir(), "missing.db")
	out.Reset()
	stderr.Reset()
	if code := Execute([]string{"relationships", "ISSUE-42", "--repo", repo, "--cache-path", missing, "--format", "json"}, &out, &stderr); code == 0 {
		t.Fatal("reading a missing cache should not succeed")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("read must not initialize a missing cache: %v", err)
	}
}

func TestSourceRelationshipsCLIAndMCPParity(t *testing.T) {
	ctx := context.Background()
	store, err := cache.NewInMemorySQLiteStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const repo = "fixture"
	const target = "ISSUE-42"
	if err := store.AddRepository(ctx, cache.RepositoryBinding{RepoID: repo, Owner: "example", Name: "fixture"}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSourceGraph(ctx, cache.SourceGraph{
		Source:     cache.Source{RepoID: repo, ID: target, Kind: "issue", Path: "issues/42.md"},
		Identities: []cache.Identity{{AliasType: "issue", Alias: "42"}},
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"PRCOMMENT-01", "PRCOMMENT-02"} {
		if err := store.UpsertSourceGraph(ctx, cache.SourceGraph{
			Source: cache.Source{RepoID: repo, ID: id, Kind: "pr_comment", Path: id + ".md", Body: "#42"},
			Links:  []cache.Link{{TargetID: target, Kind: "parent"}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	svc := service.New(store)
	for _, tc := range []struct {
		offset, want int
		more         bool
	}{{0, 1, true}, {1, 1, false}, {2, 0, false}} {
		flags := []string{"relationships", target, "--source-kind", "pr_comment", "--edge-type", "mention", "--origin", "extracted_text", "--limit", "1", "--offset", fmt.Sprint(tc.offset)}
		args := map[string]any{"target_id": target, "source_kind": "pr_comment", "edge_type": "mention", "origin": "extracted_text", "limit": 1, "offset": tc.offset}
		cliJSON, exit := parityCLI(t, svc, flags)
		mcpJSON, code := parityMCP(t, svc, "source_relationships", args)
		var cli, mcp service.SourceRelationshipsResult
		if exit != 0 || code != "" || json.Unmarshal(cliJSON, &cli) != nil || json.Unmarshal(mcpJSON, &mcp) != nil || !reflect.DeepEqual(cli, mcp) {
			t.Fatalf("CLI/MCP relationship mismatch: CLI exit=%d, MCP code=%s", exit, code)
		}
		if len(cli.Relationships) != tc.want || cli.HasMore != tc.more || cli.Coverage.Mentions.BackfillState != "not_started" || cli.Offset != tc.offset {
			t.Fatalf("transport did not apply filters/continuation: %+v", cli)
		}
		text, exit := parityCLIFormat(t, svc, flags, "text")
		if exit != 0 || !strings.Contains(string(text), "mention_backfill=not_started") || tc.want == 0 && !strings.Contains(string(text), "No matching cached relationships") {
			t.Fatalf("CLI text omitted coverage or empty state: %s", text)
		}
	}
	for _, v := range []int{0, 101} {
		cliJSON, exit := parityCLI(t, svc, []string{"relationships", target, "--limit", fmt.Sprint(v)})
		_, code := parityMCP(t, svc, "source_relationships", map[string]any{"target_id": target, "limit": v})
		if exit == 0 || code != "invalid_query" || !strings.Contains(string(cliJSON), "invalid_query") {
			t.Fatalf("invalid limit %d should be rejected on both transports", v)
		}
	}
	legacy, err := svc.GetBacklinks(ctx, service.GetBacklinksRequest{RepoID: repo, ID: target})
	if err != nil || len(legacy.Backlinks) != 2 {
		t.Fatalf("legacy backlinks must not gain extracted edges: %+v %v", legacy, err)
	}
}
