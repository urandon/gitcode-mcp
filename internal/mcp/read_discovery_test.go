package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/service"
)

func readDiscoveryResult(t *testing.T, h *RPCHandler, tool, args string) toolCallResult {
	t.Helper()
	resp := mcpObservationCall(t, h, tool, args)
	if resp.Error != nil {
		t.Fatalf("%s: %+v", tool, resp.Error)
	}
	var result toolCallResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestMCPRepoStatusDiscoversWithoutSelecting(t *testing.T) {
	ctx := context.Background()
	store, err := cache.NewInMemorySQLiteStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h := NewRPCHandlerWithToolAccess(service.New(store), ToolAccessRead)
	h.SetCapabilityPolicy(testInstancePolicy(t, "repo_status"))
	read := func(args string) (repoStatusResult, string) {
		t.Helper()
		wire := readDiscoveryResult(t, h, "repo_status", args)
		var got repoStatusResult
		decodeStructured(t, wire, &got)
		if len(wire.Content) != 1 {
			t.Fatalf("unexpected text projection: %v", wire.Content)
		}
		return got, wire.Content[0].Text
	}
	check := func(total int, state string, want []string) {
		t.Helper()
		got, text := read(`{}`)
		if got.BindingState != state || got.AvailableBindingCount == nil || *got.AvailableBindingCount != total ||
			!reflect.DeepEqual(got.AvailableBindings, want) ||
			got.RepoID != "" || got.SelectedRepoID != "" || got.SuggestedRepoID != "" || got.Status != nil {
			t.Fatalf("unexpected discovery: %+v", got)
		}
		if !strings.Contains(text, fmt.Sprintf("available_binding_count=%d", total)) ||
			(len(want) > 0 && !strings.Contains(text, "available_bindings="+strings.Join(want, ","))) {
			t.Fatalf("text is missing binding discovery: %q", text)
		}
	}
	add := func(id, owner string) {
		t.Helper()
		err := store.AddRepository(ctx, cache.RepositoryBinding{RepoID: id, Owner: owner, Name: "tools", APIBaseURL: "https://example.invalid", Scopes: []cache.RepositoryScope{cache.RepositoryScopeIssues}})
		if err != nil {
			t.Fatal(err)
		}
	}
	check(0, "nothing_bound", nil)
	add("beta/tools", "beta")
	check(1, "selection_required", []string{"beta/tools"})
	add("alpha/tools", "alpha")
	check(2, "selection_required", []string{"alpha/tools", "beta/tools"})
	missing, _ := read(`{"repo_id":"tools"}`)
	if missing.BindingState != "missing" || missing.SuggestedRepoID != "" || !reflect.DeepEqual(missing.AvailableBindings, []string{"alpha/tools", "beta/tools"}) {
		t.Fatalf("ambiguous selector produced a suggestion: %+v", missing)
	}
	exact, _ := read(`{"repo_id":"alpha/tools"}`)
	if exact.BindingState != "ready" || exact.RepoID != "alpha/tools" {
		t.Fatalf("explicit selection failed: %+v", exact)
	}
	want := make([]string, 0, 100)
	for i := 0; i < 100; i++ {
		owner := fmt.Sprintf("owner-%03d", i)
		add(owner+"/tools", owner)
	}
	want = append(want, "alpha/tools", "beta/tools")
	for i := 0; i < 98; i++ {
		want = append(want, fmt.Sprintf("owner-%03d/tools", i))
	}
	check(102, "selection_required", want)
}

type unavailableBindingRegistry struct{ cache.Store }

func (unavailableBindingRegistry) ListRepositories(context.Context) ([]cache.RepositoryBinding, error) {
	return nil, cache.ErrCacheCorruption{Detail: "fixture registry unavailable"}
}

func TestMCPRepoDiscoveryFailsClosed(t *testing.T) {
	svc := service.New(unavailableBindingRegistry{})
	denied := NewRPCHandlerWithToolAccess(svc, ToolAccessRead)
	denied.SetCapabilityPolicy(testInstancePolicy(t, "get_source"))
	if r := mcpObservationCall(t, denied, "repo_status", `{}`); r.Error == nil || r.Error.Data.Code != "tool_disabled_by_policy" {
		t.Fatalf("denied discovery: %+v", r.Error)
	}
	allowed := NewRPCHandlerWithToolAccess(svc, ToolAccessRead)
	if r := mcpObservationCall(t, allowed, "repo_status", `{}`); r.Error == nil || r.Error.Data.Code != "cache_corruption" {
		t.Fatalf("registry error misreported: %+v", r.Error)
	}
}

func TestMCPSearchTextIDChainsToGetSource(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	h := NewRPCHandlerWithToolAccess(service.New(store), ToolAccessRead)
	h.SetCapabilityPolicy(testInstancePolicy(t, "search_sources", "get_source"))
	wire := readDiscoveryResult(t, h, "search_sources", `{"repo_id":"fixture-a","query":"parity","mode":"full_text","kind":"issue","limit":1}`)
	var got service.SearchSourcesResult
	decodeStructured(t, wire, &got)
	if len(got.Results) != 1 || len(wire.Content) != 1 {
		t.Fatalf("unexpected search response: %+v", got)
	}
	_, tail, ok := strings.Cut(wire.Content[0].Text, "stable_source_id=")
	if !ok || len(strings.Fields(tail)) == 0 {
		t.Fatal("text hit does not carry an actionable stable ID")
	}
	id := strings.Fields(tail)[0]
	if id != "ISSUE-42" || id != got.Results[0].ID {
		t.Fatalf("text id %q differs from structured hit %q", id, got.Results[0].ID)
	}
	var source service.SourceRecord
	decodeStructured(t, readDiscoveryResult(t, h, "get_source", `{"repo_id":"fixture-a","id":`+strconvJSON(id)+`}`), &source)
	if source.ID != id || !strings.Contains(source.Body, "parity issue body") {
		t.Fatalf("search result did not resolve: %+v", source)
	}
}
