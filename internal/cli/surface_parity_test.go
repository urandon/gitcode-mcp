package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/capability"
	"gitcode-mcp/internal/gitcode"
	"gitcode-mcp/internal/mcp"
	"gitcode-mcp/internal/service"
)

func parityCache(t *testing.T) *service.Service {
	return parityCacheWithRows(t, 24)
}

func parityCacheWithRows(t *testing.T, count int) *service.Service {
	t.Helper()
	ctx := context.Background()
	store, err := cache.NewInMemorySQLiteStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.AddRepository(ctx, cache.RepositoryBinding{RepoID: "fixture", Owner: "owner", Name: "repo", Scopes: []cache.RepositoryScope{cache.RepositoryScopeIssues}}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 1; i <= count; i++ {
		provenance := cache.ProvenanceLive
		if i%2 == 0 {
			provenance = cache.ProvenanceFixture
		}
		id := fmt.Sprintf("ISSUE-%02d", i)
		kind := "issue"
		if i == 24 {
			kind = "task"
		}
		if err := store.UpsertSource(ctx, cache.Source{RepoID: "fixture", ID: id, Kind: kind, Path: fmt.Sprintf("issues/%d.md", i), Title: "Parity fixture", Body: "Parity evidence", Status: "open", ContentHash: id, Provenance: provenance, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	return service.New(store)
}

func parityCLI(t *testing.T, svc queryService, args []string) (json.RawMessage, int) {
	return parityCLIFormat(t, svc, args, "json")
}

func parityCLIFormat(t *testing.T, svc queryService, args []string, format string) (json.RawMessage, int) {
	t.Helper()
	dir := t.TempDir()
	src := &repoInitLocalSource{env: map[string]string{}, cwd: dir, homeDir: dir, configDir: filepath.Join(dir, "config"), cacheDir: filepath.Join(dir, "cache")}
	factory := func(context.Context, string) (queryService, func() error, error) { return svc, nil, nil }
	var out, stderr bytes.Buffer
	args = append(args, "--repo", "fixture", "--format", format, "--offline")
	code := executeWithFactoryAndDeps(args, &out, &stderr, factory, localCommandDeps{Source: src})
	if code != 0 && out.Len() == 0 {
		return append(json.RawMessage(nil), stderr.Bytes()...), code
	}
	return append(json.RawMessage(nil), out.Bytes()...), code
}

func parityMCP(t *testing.T, svc *service.Service, tool string, args map[string]any) (json.RawMessage, string) {
	return parityMCPCall(t, tool, args, func(in io.Reader, out io.Writer) *mcp.Server { return mcp.New(in, out, io.Discard, svc, nil) })
}

func parityMCPCall(t *testing.T, tool string, args map[string]any, create func(io.Reader, io.Writer) *mcp.Server) (json.RawMessage, string) {
	t.Helper()
	args["repo_id"] = "fixture"
	frame, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	srv := create(strings.NewReader(string(frame)+"\n"), &out)
	if err := srv.Serve(); err != nil {
		t.Fatal(err)
	}
	var response struct {
		Result struct {
			StructuredContent json.RawMessage `json:"structuredContent"`
		} `json:"result"`
		Error *struct {
			Data struct {
				Code string `json:"code"`
			} `json:"data"`
		} `json:"error"`
	}
	if json.Unmarshal(out.Bytes(), &response) != nil {
		t.Fatal("invalid MCP parity response")
	}
	if response.Error != nil {
		return nil, response.Error.Data.Code
	}
	return response.Result.StructuredContent, ""
}

func TestCachedReadBehavioralParity(t *testing.T) {
	for _, tc := range []struct {
		name, tool string
		cli        []string
		mcp        map[string]any
		want       int
		provenance string
	}{
		{"list default", "list_sources", []string{"list"}, map[string]any{}, 20, ""},
		{"list provenance", "list_sources", []string{"list", "--provenance", "live"}, map[string]any{"provenance": "live"}, 12, "live"},
		{"search provenance", "search_sources", []string{"search", "Parity", "--mode", "full_text", "--provenance", "live"}, map[string]any{"query": "Parity", "mode": "full_text", "provenance": "live"}, 12, "live"},
		{"list explicit page", "list_sources", []string{"list", "--limit", "3", "--offset", "21"}, map[string]any{"limit": 3, "offset": 21}, 3, ""},
		{"list max", "list_sources", []string{"list", "--limit", "100"}, map[string]any{"limit": 100}, 24, ""},
		{"list legacy kind", "list_sources", []string{"list", "--kind", "task"}, map[string]any{"kind": "task"}, 1, "fixture"},
		{"search legacy kind", "search_sources", []string{"search", "Parity", "--kind", "task", "--mode", "full_text"}, map[string]any{"query": "Parity", "kind": "task", "mode": "full_text"}, 1, "fixture"},
		{"search alias default hybrid", "search_sources", []string{"search_sources", "Parity"}, map[string]any{"query": "Parity"}, 20, ""},
		{"search paged filter", "search_sources", []string{"search", "Parity", "--mode", "full-text", "--provenance", "fixture", "--limit", "2", "--offset", "3"}, map[string]any{"query": "Parity", "mode": "full_text", "provenance": "fixture", "limit": 2, "offset": 3}, 2, "fixture"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := parityCache(t)
			cli, code := parityCLI(t, svc, tc.cli)
			remote, failure := parityMCP(t, svc, tc.tool, tc.mcp)
			if code != 0 || failure != "" {
				t.Fatalf("parity call failed: CLI=%d MCP=%s", code, failure)
			}
			var cliResult, mcpResult any
			if json.Unmarshal(cli, &cliResult) != nil || json.Unmarshal(remote, &mcpResult) != nil || !reflect.DeepEqual(cliResult, mcpResult) {
				t.Fatal("complete structured service result diverged")
			}
			var a, b struct {
				Results []struct{ ID, Provenance string }
			}
			if json.Unmarshal(cli, &a) != nil || json.Unmarshal(remote, &b) != nil {
				t.Fatal("invalid parity result")
			}
			if len(a.Results) != tc.want || len(b.Results) != tc.want {
				t.Fatalf("result count: CLI=%d MCP=%d want=%d", len(a.Results), len(b.Results), tc.want)
			}
			for i := range a.Results {
				if a.Results[i] != b.Results[i] || tc.provenance != "" && a.Results[i].Provenance != tc.provenance {
					t.Fatal("source identity/provenance diverged")
				}
			}
		})
	}
}

func TestCachedReadErrorParity(t *testing.T) {
	for _, tc := range []struct {
		name, tool, want string
		cli              []string
		args             map[string]any
	}{
		{"list negative", "list_sources", "invalid_query", []string{"list", "--limit", "-1"}, map[string]any{"limit": -1}},
		{"list zero", "list_sources", "invalid_query", []string{"list", "--limit", "0"}, map[string]any{"limit": 0}},
		{"list excessive", "list_sources", "invalid_query", []string{"list", "--limit", "101"}, map[string]any{"limit": 101}},
		{"list offset", "list_sources", "invalid_query", []string{"list", "--offset", "-1"}, map[string]any{"offset": -1}},
		{"search excessive", "search_sources", "invalid_query", []string{"search", "Parity", "--limit", "101"}, map[string]any{"query": "Parity", "limit": 101}},
		{"search zero", "search_sources", "invalid_query", []string{"search", "Parity", "--limit", "0"}, map[string]any{"query": "Parity", "limit": 0}},
		{"search mode", "search_sources", "invalid_query", []string{"search", "Parity", "--mode", "unsupported"}, map[string]any{"query": "Parity", "mode": "unsupported"}},
		{"search empty", "search_sources", "invalid_query", []string{"search", " "}, map[string]any{"query": " "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := parityCache(t)
			raw, exit := parityCLI(t, svc, tc.cli)
			_, code := parityMCP(t, svc, tc.tool, tc.args)
			var envelope struct {
				Code string `json:"failure_class"`
			}
			if json.Unmarshal(raw, &envelope) != nil || exit == 0 || envelope.Code != tc.want || code != tc.want {
				t.Fatalf("typed errors differ: CLI exit=%d code=%s MCP=%s want=%s", exit, envelope.Code, code, tc.want)
			}
		})
	}
}

func TestCacheReadEmptyPageParity(t *testing.T) {
	svc := parityCache(t)
	for _, tc := range []struct {
		name, tool, want string
		cli              []string
		mcp              map[string]any
	}{
		{"missing kind", "list_sources", service.CacheReadNoMatches, []string{"list", "--kind", "wiki"}, map[string]any{"kind": "wiki"}},
		{"label miss", "list_sources", service.CacheReadNoMatches, []string{"list", "--filter-label", "never"}, map[string]any{"labels": []string{"never"}}},
		{"exhausted", "list_sources", service.CacheReadPageExhausted, []string{"list", "--offset", "24"}, map[string]any{"offset": 24}},
		{"hybrid fallback", "search_sources", service.CacheReadNoMatches, []string{"search", "nonexistentword"}, map[string]any{"query": "nonexistentword"}},
		{"backlinks", "source_backlinks", service.CacheReadNoMatches, []string{"backlinks", "ISSUE-01"}, map[string]any{"id": "ISSUE-01"}},
		{"backlinks exhausted", "source_backlinks", service.CacheReadPageExhausted, []string{"backlinks", "ISSUE-01", "--offset", "2"}, map[string]any{"id": "ISSUE-01", "offset": 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cliJSON, exit := parityCLI(t, svc, tc.cli)
			var wire bytes.Buffer
			mcpJSON, code := parityMCPCall(t, tc.tool, tc.mcp, func(in io.Reader, out io.Writer) *mcp.Server {
				return mcp.New(in, io.MultiWriter(out, &wire), io.Discard, svc, nil)
			})
			if exit != 0 || code != "" {
				t.Fatalf("CLI exit=%d, MCP code=%s", exit, code)
			}
			var cli, mcp struct {
				CacheRead      service.CacheReadEvidence `json:"cache_read"`
				HasMore        bool                      `json:"has_more"`
				NextOffset     *int                      `json:"next_offset"`
				FallbackReason string                    `json:"fallback_reason"`
			}
			if json.Unmarshal(cliJSON, &cli) != nil || json.Unmarshal(mcpJSON, &mcp) != nil || cli != mcp {
				t.Fatal("structured evidence diverged")
			}
			if cli.CacheRead.State != tc.want || cli.CacheRead.Scope != "selected_repository_cache" || cli.CacheRead.RemoteCoverage != "unknown" || cli.HasMore || cli.NextOffset != nil {
				t.Fatalf("unexpected page evidence: %+v", cli)
			}
			if tc.name == "hybrid fallback" && cli.FallbackReason != "rag_disabled" {
				t.Fatalf("lost fallback evidence: %+v", cli)
			}
			cliText, textExit := parityCLIFormat(t, svc, tc.cli, "text")
			for _, fragment := range []string{"cache_read_state=" + tc.want, "remote_coverage=unknown"} {
				if textExit != 0 || !bytes.Contains(cliText, []byte(fragment)) || !bytes.Contains(wire.Bytes(), []byte(fragment)) {
					t.Fatalf("missing evidence %q in one of the text surfaces", fragment)
				}
			}
		})
	}
}

func TestCachedRecordMissRecoveryParity(t *testing.T) {
	svc := parityCache(t)
	denySync, err := capability.CompilePolicy(false, capability.PolicyLayer{Source: "machine", Specification: &capability.Specification{Ceiling: capability.Rule{Deny: []string{"sync_live"}}}})
	if err != nil {
		t.Fatal(err)
	}
	cliJSON, exit := parityCLI(t, svc, []string{"get", "issue:99"})
	if exit != 3 || !bytes.Contains(cliJSON, []byte(service.CacheReadOperatorHandoff)) || !bytes.Contains(cliJSON, []byte(service.CacheReadRecordNotCached)) {
		t.Fatalf("offline CLI miss: exit=%d, result=%s", exit, cliJSON)
	}
	for _, tc := range []struct {
		name        string
		access      mcp.ToolAccess
		live        bool
		policy      *capability.Policy
		id          string
		wantRefresh bool
	}{
		{"read ceiling", mcp.ToolAccessRead, true, nil, "issue:99", false},
		{"denied sync", mcp.ToolAccessWrite, true, denySync, "issue:99", false},
		{"fixture provider", mcp.ToolAccessWrite, false, nil, "issue:99", false},
		{"live", mcp.ToolAccessWrite, true, nil, "issue:99", true},
		{"unbound scope", mcp.ToolAccessWrite, true, nil, "wiki:home", false},
		{"stable ID is not a number", mcp.ToolAccessWrite, true, nil, "ISSUE-99", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var wire bytes.Buffer
			_, code := parityMCPCall(t, "get_source", map[string]any{"id": tc.id}, func(in io.Reader, out io.Writer) *mcp.Server {
				result := io.MultiWriter(out, &wire)
				srv := mcp.NewWithToolAccess(in, result, io.Discard, svc, nil, tc.access)
				if tc.live {
					srv = mcp.NewWithToolAccess(in, result, io.Discard, &paritySyncSpy{Service: svc}, nil, tc.access)
				}
				srv.SetCapabilityPolicy(tc.policy)
				return srv
			})
			var response struct {
				Error struct {
					Message string
					Data    struct {
						CacheRead   service.CacheReadEvidence `json:"cache_read"`
						Remediation string
					}
				}
			}
			if json.Unmarshal(wire.Bytes(), &response) != nil || code != "not_found" || response.Error.Data.CacheRead.State != service.CacheReadRecordNotCached {
				t.Fatal("missing exact-record error evidence")
			}
			remediation := response.Error.Data.Remediation
			if tc.wantRefresh {
				if !strings.Contains(remediation, `call sync_live with {"issues":true,"remote_alias":"issue:99","repo_id":"fixture"}`) ||
					!strings.Contains(remediation, "retry with the returned results[0].record.stable_source_id") {
					t.Fatalf("wrong targeted remediation: %s", remediation)
				}
			} else if remediation != service.CacheReadOperatorHandoff {
				t.Fatalf("expected operator handoff, got %q", remediation)
			}
			if !strings.Contains(response.Error.Message, remediation) || !strings.Contains(response.Error.Message, "remote coverage is unknown") {
				t.Fatal("text-only agent did not receive the evidence and remediation")
			}
		})
	}
}

func TestCacheReadEmptyRepositoryParity(t *testing.T) {
	svc := parityCacheWithRows(t, 0)
	raw, exit := parityCLI(t, svc, []string{"list"})
	_, class := parityMCP(t, svc, "list_sources", map[string]any{})
	if exit != 2 || class != "cache_empty" || !bytes.Contains(raw, []byte(`"state":"cache_empty"`)) {
		t.Fatalf("true empty cache: CLI exit=%d, MCP code=%s", exit, class)
	}
	cli, exit := parityCLI(t, svc, []string{"search", "needle"})
	remote, class := parityMCP(t, svc, "search_sources", map[string]any{"query": "needle"})
	var a, b service.SearchSourcesResult
	if exit != 0 || class != "" || json.Unmarshal(cli, &a) != nil || json.Unmarshal(remote, &b) != nil ||
		a.CacheRead == nil || b.CacheRead == nil || a.CacheRead.State != service.CacheReadEmpty || *a.CacheRead != *b.CacheRead {
		t.Fatalf("empty search: CLI exit=%d, MCP code=%s, CLI result=%s, MCP result=%s", exit, class, cli, remote)
	}
}

func TestCacheReadCLIRefreshPreservesCacheOverride(t *testing.T) {
	var out, stderr bytes.Buffer
	cacheOverride := filepath.Join(t.TempDir(), "explicit.db")
	opts := options{repo: "fixture", format: "json", cachePath: cacheOverride}
	exit := dispatch(context.Background(), parityCache(t), "get", []string{"issue:99"}, opts, &out, &stderr, startupPlan{}, localCommandDeps{})
	var failure struct {
		Remediation string `json:"remediation"`
	}
	if exit != 3 || json.Unmarshal(stderr.Bytes(), &failure) != nil ||
		!strings.Contains(failure.Remediation, "append the original --cache-path option") ||
		!strings.Contains(failure.Remediation, "gitcode-mcp sync --repo 'fixture' --issues --input 'issue:99' --format json") ||
		!strings.Contains(failure.Remediation, "retry with the returned record.stable_source_id") ||
		strings.Contains(stderr.String(), cacheOverride) {
		t.Fatal("remediation must require the same cache without revealing its path")
	}
}

// Only the dispatch boundary is exercised here: no provider write/credential
// startup is run. Real offline CLI factory and MCP stdio are tested above, and
// write lifecycle/readback/replay is covered by the adapter/service fixtures.
type parityWriteSpy struct {
	*service.Service
	requests []service.WriteCommandRequest
}

type paritySyncSpy struct {
	*service.Service
	requests []service.BulkSyncRequest
}

func (s *paritySyncSpy) ProviderMode() gitcode.ProviderMode { return gitcode.ProviderModeLive }
func (s *paritySyncSpy) BulkSyncIssues(_ context.Context, req service.BulkSyncRequest) (*service.SyncResourcesResult, error) {
	s.requests = append(s.requests, req)
	return &service.SyncResourcesResult{}, nil
}

func TestBoundedSyncDelegationParity(t *testing.T) {
	for _, tc := range []struct{ pages, records, perPage int }{{1, 5, 25}, {2, 7, 100}} {
		spy := &paritySyncSpy{Service: parityCache(t)}
		_, exit := parityCLI(t, spy, []string{"sync", "--issues", "--max-pages", fmt.Sprint(tc.pages), "--max-records", fmt.Sprint(tc.records), "--per-page", fmt.Sprint(tc.perPage), "--progress", "off"})
		_, failure := parityMCPCall(t, "sync_live", map[string]any{"issues": true, "max_pages": tc.pages, "max_records": tc.records, "per_page": tc.perPage}, func(in io.Reader, out io.Writer) *mcp.Server {
			return mcp.NewWithToolAccess(in, out, io.Discard, spy, nil, mcp.ToolAccessWrite)
		})
		if exit != 0 || failure != "" || len(spy.requests) != 2 {
			t.Fatal("bounded sync dispatch failed")
		}
		for _, req := range spy.requests {
			if req.RepoID != "fixture" || req.PerPage != tc.perPage || req.Bounds == nil || req.Bounds.MaxPages != tc.pages || req.Bounds.MaxRecords != tc.records {
				t.Fatal("bounded sync semantics diverged")
			}
		}
	}
}

func TestSyncDefaultDelegationParity(t *testing.T) {
	spy := &paritySyncSpy{Service: parityCache(t)}
	_, exit := parityCLI(t, spy, []string{"sync", "--issues", "--progress", "off"})
	_, failure := parityMCPCall(t, "sync_live", map[string]any{"issues": true}, func(in io.Reader, out io.Writer) *mcp.Server {
		return mcp.NewWithToolAccess(in, out, io.Discard, spy, nil, mcp.ToolAccessWrite)
	})
	if exit != 0 || failure != "" || len(spy.requests) != 2 {
		t.Fatal("sync default triage failed to delegate")
	}
	for _, req := range spy.requests {
		if req.PerPage != 100 || req.Bounds == nil || req.Bounds.MaxPages != 1 || req.Bounds.MaxRecords != 100 || req.Bounds.MaxListPages != 1 {
			t.Fatal("foreground sync omission must delegate the same finite collection slice")
		}
	}
}

func TestListDefaultDoesNotTruncateAggregateSyncStatus(t *testing.T) {
	svc := parityCache(t)
	listed, err := svc.ListSources(context.Background(), service.ListSourcesRequest{RepoID: "fixture"})
	if err != nil || len(listed.Results) != 20 || listed.Limit != 20 {
		t.Fatal("public list default differs")
	}
	status, err := svc.SyncStatus(context.Background(), service.ListSourcesRequest{RepoID: "fixture"})
	if err != nil || len(status.Results)+len(status.Warnings) != 24 || status.Limit != 0 {
		t.Fatalf("aggregate coverage was truncated by public query pagination: results=%d warnings=%d limit=%d error=%v", len(status.Results), len(status.Warnings), status.Limit, err)
	}
}

func (s *parityWriteSpy) UpdateIssue(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	s.requests = append(s.requests, req)
	return service.WriteCommandResult{Command: "update-issue", Status: "succeeded"}, nil
}

func TestIssueWriteOmissionClearDelegationParity(t *testing.T) {
	for _, tc := range []struct {
		name  string
		flags []string
		args  map[string]any
	}{
		{"omitted", nil, map[string]any{}},
		{"set", []string{"--milestone", "MILESTONE-1"}, map[string]any{"milestone": "MILESTONE-1"}},
		{"clear", []string{"--clear-milestone"}, map[string]any{"clear_milestone": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spy := &parityWriteSpy{Service: parityCache(t)}
			opts, rest, err := parseOptions("update-issue", append([]string{"--repo", "fixture", "--number", "7", "--live", "--idempotency-key", "parity-write", "--format", "json"}, tc.flags...))
			if err != nil {
				t.Fatal(err)
			}
			var out, stderr bytes.Buffer
			if code := dispatch(context.Background(), spy, "update-issue", rest, opts, &out, &stderr, startupPlan{}, localCommandDeps{}); code != 0 {
				t.Fatalf("CLI dispatch=%d", code)
			}
			tc.args["number"], tc.args["write_mode"], tc.args["idempotency_key"] = 7, "live", "parity-write"
			_, failure := parityMCPCall(t, "update_issue", tc.args, func(in io.Reader, out io.Writer) *mcp.Server {
				return mcp.NewWithToolAccess(in, out, io.Discard, spy, nil, mcp.ToolAccessWrite)
			})
			if failure != "" || len(spy.requests) != 2 {
				t.Fatal("write delegation failed")
			}
			// Labels nil/empty both mean omitted in this request contract (and
			// have the same omitempty JSON). Never normalize clear_milestone.
			a, _ := json.Marshal(spy.requests[0])
			b, _ := json.Marshal(spy.requests[1])
			if !bytes.Equal(a, b) {
				t.Fatal("write omission/clear/delegation semantics diverged")
			}
		})
	}
}
