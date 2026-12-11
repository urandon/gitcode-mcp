package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/service"
)

// TestAIUXActiveCacheProbe is opt-in. It opens exactly the supplied database
// in SQLite read-only mode and prints only counts, sizes and elapsed times.
// Neither the repository identity nor a reply body enters the report.
func TestAIUXActiveCacheProbe(t *testing.T) {
	path, repo := os.Getenv("GITCODE_MCP_AIUX_CACHE"), os.Getenv("GITCODE_MCP_AIUX_REPO")
	if path == "" || repo == "" {
		t.Skip("explicit active-cache path and binding required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	store, err := cache.NewSQLiteReadOnlyStore(ctx, path)
	if err != nil {
		var schema *cache.SchemaVersionError
		if errors.As(err, &schema) {
			t.Fatalf("read-only probe schema blocked: detected=%d expected=%d", schema.Compat.DetectedVersion, schema.Compat.ExpectedVersion)
		}
		t.Fatal("cannot open the explicit cache read-only")
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.GetRepository(ctx, repo); err != nil {
		t.Fatal("binding unavailable in the explicit cache")
	}
	h := NewRPCHandlerWithToolAccess(service.New(store), ToolAccessRead)
	type row struct {
		ID       string `json:"id"`
		SourceID string `json:"source_id"`
	}
	type page struct {
		Results       []row `json:"results"`
		Backlinks     []row `json:"backlinks"`
		Relationships []row `json:"relationships"`
		Discussions   []struct {
			Comments []row `json:"comments"`
		} `json:"discussions"`
		Next     *int                         `json:"next_offset"`
		HasMore  *bool                        `json:"has_more"`
		ID       string                       `json:"id"`
		Coverage service.RelationshipCoverage `json:"coverage"`
	}
	call := func(label, tool string, args map[string]any, seen map[string]bool) page {
		t.Helper()
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		args["repo_id"] = repo
		start := time.Now()
		reply := uxRPC(ctx, h, "tools/call", toolCallParams{Name: tool, Arguments: mustUXJSON(args)})
		elapsed := time.Since(start)
		plain, structured := uxChannels(reply)
		if reply.Error != nil {
			code := "unclassified"
			if reply.Error.Data != nil {
				code = reply.Error.Data.Code
			}
			t.Logf("%s: %s timeout=%t elapsed_ms=%d", label, code, ctx.Err() == context.DeadlineExceeded, elapsed.Milliseconds())
			return page{}
		}
		var got page
		if json.Unmarshal(structured, &got) != nil {
			t.Fatal("aggregate probe could not decode a result")
		}
		rows := append(append(got.Results, got.Backlinks...), got.Relationships...)
		for _, discussion := range got.Discussions {
			rows = append(rows, discussion.Comments...)
		}
		duplicates := 0
		for _, entry := range rows {
			id := entry.ID
			if id == "" {
				id = entry.SourceID
			}
			if id == "" {
				t.Fatal("aggregate probe found a row without an actionable ID")
			}
			if seen[id] {
				duplicates++
			}
			seen[id] = true
		}
		t.Logf("%s: rows=%d duplicate_ids=%d continuation_reported=%t more=%t text_bytes=%d structured_bytes=%d elapsed_ms=%d",
			label, len(rows), duplicates, got.HasMore != nil, got.HasMore != nil && *got.HasMore, len(plain), len(structured), elapsed.Milliseconds())
		return got
	}
	sequence := func(label, tool string, args map[string]any) {
		seen := map[string]bool{}
		p := call(label+" #1", tool, args, seen)
		if p.Next != nil {
			args["offset"] = *p.Next
			call(label+" #2", tool, args, seen)
		}
	}
	for _, kind := range []string{"issue", "pull_request", "issue_comment", "pr_comment"} {
		sequence(kind+" sample", "list_sources", map[string]any{"kind": kind, "limit": 100})
	}
	if id := os.Getenv("GITCODE_MCP_AIUX_TARGET"); id != "" {
		sequence("incoming links", "source_backlinks", map[string]any{"id": id, "limit": 100})
		p := call("typed incoming links", "source_relationships", map[string]any{"target_id": id, "limit": 100}, map[string]bool{})
		t.Logf("relationship coverage: mentions=%s provider=%s", p.Coverage.Mentions.BackfillState, p.Coverage.ProviderRelations)
	}
	if number, _ := strconv.Atoi(os.Getenv("GITCODE_MCP_AIUX_PR")); number > 0 {
		sequence("discussion sample", "list_pr_discussions", map[string]any{"number": number, "limit": 100})
	}
	for i, query := range []string{"translation block", "PGO"} {
		p := call([]string{"lexical phrase", "lexical token"}[i], "search_sources", map[string]any{"kind": "issue", "query": query, "mode": "full_text", "limit": 10}, map[string]bool{})
		if len(p.Results) > 0 {
			id := p.Results[0].ID
			if id == "" {
				id = p.Results[0].SourceID
			}
			record := call("stable ID readback", "get_source", map[string]any{"id": id}, map[string]bool{})
			t.Logf("stable ID round trip=%t", record.ID == id)
		}
	}
}

func mustUXJSON(value any) json.RawMessage {
	data, _ := json.Marshal(value)
	return data
}
