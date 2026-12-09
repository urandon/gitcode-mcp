package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"gitcode-mcp/internal/auth"
	"gitcode-mcp/internal/buildinfo"
	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/capability"
	"gitcode-mcp/internal/config"
	"gitcode-mcp/internal/diagnostics"
	"gitcode-mcp/internal/gitcode"
	"gitcode-mcp/internal/rag"
	"gitcode-mcp/internal/repositorydocs"
	"gitcode-mcp/internal/service"
	"gitcode-mcp/internal/servicectl"
)

func TestIssueUpdateStateSchemaUsesPublicValues(t *testing.T) {
	schema := writeToolInputSchema("update_issue")
	state, ok := schema.Properties["state"]
	if !ok {
		t.Fatal("update_issue schema missing state")
	}
	if !reflect.DeepEqual(state.Enum, []string{"open", "closed"}) {
		t.Fatalf("update_issue state enum=%v, want [open closed]", state.Enum)
	}
	if milestone, ok := schema.Properties["milestone"]; !ok || milestone.Type != "string" {
		t.Fatalf("update_issue milestone schema=%#v present=%t", milestone, ok)
	}
	if clear, ok := schema.Properties["clear_milestone"]; !ok || clear.Type != "boolean" {
		t.Fatalf("update_issue clear_milestone schema=%#v present=%t", clear, ok)
	}
	createSchema := writeToolInputSchema("create_issue")
	if milestone, ok := createSchema.Properties["milestone"]; !ok || milestone.Type != "string" {
		t.Fatalf("create_issue milestone schema=%#v present=%t", milestone, ok)
	}
}

func TestRepositoryDocsSchemasAllowRepoOnlyAuthorityResolution(t *testing.T) {
	for _, name := range []string{"repository_docs_sources", "repository_docs_policy", "repository_docs_plan", "repository_docs_status", "repository_docs_search", "repository_docs_index"} {
		schema := toolDefinitionByName(name).InputSchema
		if !containsString(schema.Required, "repo_id") {
			t.Fatalf("%s required=%v, want repo_id", name, schema.Required)
		}
		if containsString(schema.Required, "registration_id") || containsString(schema.Required, "source_registration_id") || containsString(schema.Required, "source_registration_generation") {
			t.Fatalf("%s unexpectedly requires opaque selector: %v", name, schema.Required)
		}
	}
	if !containsString(toolDefinitionByName("repository_docs_search").InputSchema.Required, "query") {
		t.Fatal("repository_docs_search must still require query")
	}
	if registered, ok := (&Server{}).toolRegistry()["repository_docs_sources"]; !ok || registered.handler == nil || registered.definition.Name != "repository_docs_sources" {
		t.Fatalf("repository_docs_sources is not callable through the MCP registry: registered=%+v ok=%t", registered.definition, ok)
	}
}

func TestIssueWriteSchemasDistinguishNumberFromStableID(t *testing.T) {
	for _, name := range []string{"add_issue_comment", "update_issue_comment", "update_issue", "set_issue_milestone", "clear_issue_milestone", "link_pr_issue", "add_label"} {
		schema := writeToolInputSchema(name)
		issueID, ok := schema.Properties["issue_id"]
		if !ok || issueID.Type != "string" || !strings.Contains(issueID.Description, "Stable source id") {
			t.Fatalf("%s issue_id schema=%#v present=%t", name, issueID, ok)
		}
		numberName := "number"
		if name == "link_pr_issue" {
			numberName = "issue_number"
		}
		number, ok := schema.Properties[numberName]
		if !ok || !strings.Contains(number.Description, "Repository-local") || !strings.Contains(number.Description, "never use a provider id") {
			t.Fatalf("%s %s schema=%#v present=%t", name, numberName, number, ok)
		}
		for _, required := range schema.Required {
			if required == numberName {
				t.Fatalf("%s requires %s even though issue_id is an alternative: %#v", name, numberName, schema.Required)
			}
		}
	}
}

func TestMCPRepoScopedDuplicateAlias(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	ctx := context.Background()
	if err := store.AddRepository(ctx, cache.RepositoryBinding{RepoID: "fixture-b", Owner: "owner-b", Name: "repo-b", APIBaseURL: "https://example.invalid/api", Scopes: []cache.RepositoryScope{cache.RepositoryScopeIssues, cache.RepositoryScopeWiki}}); err != nil {
		t.Fatal(err)
	}
	for _, repoID := range []string{"fixture-a", "fixture-b"} {
		if err := store.UpsertSourceGraph(ctx, cache.SourceGraph{Source: cache.Source{RepoID: repoID, ID: "ISSUE-42", Kind: "issue", Path: repoID + "/issues/42.md", Title: repoID, Body: repoID + " body", Status: "open", ContentHash: repoID + "42"}, Identities: []cache.Identity{{RepoID: repoID, AliasType: "issue", Alias: "42", Remote: cache.RemoteAlias{Type: "issue", ID: "42"}}}}); err != nil {
			t.Fatal(err)
		}
	}
	svc := service.New(store)
	srv, r, w, stderr := newPipeServer(svc)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = srv.Serve() }()
	call := func(repoID string) service.SourceRecord {
		req := map[string]any{"jsonrpc": "2.0", "id": repoID, "method": "tools/call", "params": map[string]any{"name": "get_source", "arguments": map[string]any{"repo_id": repoID, "id": "issue:42"}}}
		b, _ := json.Marshal(req)
		_, _ = r.Write(append(b, '\n'))
		line, err := readLine(w)
		if err != nil {
			t.Fatalf("read response: %v (stderr: %s)", err, stderr.String())
		}
		var resp response
		if err := json.Unmarshal(line, &resp); err != nil || resp.Error != nil {
			t.Fatalf("response=%s err=%v", string(line), err)
		}
		var tc toolCallResult
		if err := json.Unmarshal(resp.Result, &tc); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(tc.StructuredContent)
		var record service.SourceRecord
		if err := json.Unmarshal(raw, &record); err != nil {
			t.Fatal(err)
		}
		return record
	}
	a := call("fixture-a")
	b := call("fixture-b")
	if a.RepoID != "fixture-a" || b.RepoID != "fixture-b" || a.Body == b.Body {
		t.Fatalf("scoped MCP records crossed repos: a=%#v b=%#v", a, b)
	}
	r.Close()
	wg.Wait()
}

func TestMCPRepoStatusIncludesRuntimeAndIssueCommentDiagnostics(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	handler := NewRPCHandler(service.New(store))
	id := json.RawMessage(`1`)
	params := json.RawMessage(`{"name":"repo_status","arguments":{"repo_id":"fixture-a"}}`)
	resp, ok := handler.Handle(context.Background(), request{JSONRPC: "2.0", ID: &id, Method: "tools/call", Params: &params})
	if !ok || resp == nil || resp.Error != nil {
		t.Fatalf("response=%#v ok=%t", resp, ok)
	}
	var result toolCallResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatal(err)
	}
	var structured repoStatusResult
	decodeStructured(t, result, &structured)
	if structured.Status == nil || structured.Status.BinaryVersion != buildinfo.Current().Version || structured.Status.CacheSchemaVersion != cache.CurrentSchemaVersion() || structured.Status.ExpectedCacheSchemaVersion != cache.CurrentSchemaVersion() || structured.Status.CacheState != "ready" || structured.Status.IssueCommentQueueState != "available" || structured.Status.IssueCommentQueue == nil {
		t.Fatalf("repo status=%#v", structured)
	}
	expectedSchema := fmt.Sprintf("cache_schema=%d/%d", cache.CurrentSchemaVersion(), cache.CurrentSchemaVersion())
	if len(result.Content) != 1 || !strings.Contains(result.Content[0].Text, "binary_version=") || !strings.Contains(result.Content[0].Text, expectedSchema) || !strings.Contains(result.Content[0].Text, "issue_comments=") {
		t.Fatalf("repo status content=%#v", result.Content)
	}
}

func TestMCPMissingRepositoryBindingReturnsExplicitRecoveryContext(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	handler := NewRPCHandler(service.New(store))
	handler.SetRuntimeContext(RuntimeContext{EffectiveCachePath: "/safe/cache.db", CachePathSource: "explicit-yaml", ConfigReference: "/safe/config.yaml"})

	callTool := func(name string, arguments map[string]any) toolCallResult {
		t.Helper()
		id := json.RawMessage(`1`)
		paramsBytes, err := json.Marshal(map[string]any{"name": name, "arguments": arguments})
		if err != nil {
			t.Fatal(err)
		}
		params := json.RawMessage(paramsBytes)
		resp, ok := handler.Handle(context.Background(), request{JSONRPC: "2.0", ID: &id, Method: "tools/call", Params: &params})
		if !ok || resp == nil || resp.Error != nil {
			t.Fatalf("%s response=%#v ok=%t", name, resp, ok)
		}
		var result toolCallResult
		if err := json.Unmarshal(resp.Result, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}

	statusCall := callTool("repo_status", map[string]any{"repo_id": "repo-a"})
	var status repoStatusResult
	decodeStructured(t, statusCall, &status)
	if status.BindingState != "missing" || status.SelectedRepoID != "repo-a" || status.SuggestedRepoID != "fixture-a" || !reflect.DeepEqual(status.AvailableBindings, []string{"fixture-a"}) {
		t.Fatalf("repo_status=%+v", status)
	}
	if status.Runtime.EffectiveCachePath != "/safe/cache.db" || status.Runtime.CachePathSource != "explicit-yaml" || status.Runtime.ConfigReference != "/safe/config.yaml" {
		t.Fatalf("runtime=%+v", status.Runtime)
	}
	if len(status.Diagnostics) != 1 || status.Diagnostics[0].Code != "missing_repository_binding" || !strings.Contains(status.Diagnostics[0].Remediation, `repo_id="fixture-a"`) {
		t.Fatalf("diagnostics=%+v", status.Diagnostics)
	}
	if len(statusCall.Content) != 1 || !strings.Contains(statusCall.Content[0].Text, "binding_state=missing") || !strings.Contains(statusCall.Content[0].Text, "suggested_repo_id=fixture-a") || !strings.Contains(statusCall.Content[0].Text, "effective_cache_path=/safe/cache.db") {
		t.Fatalf("content=%+v", statusCall.Content)
	}

	doctorCall := callTool("doctor", map[string]any{"repo_id": "repo-a"})
	var doctor doctorResult
	decodeStructured(t, doctorCall, &doctor)
	if doctor.Status != "degraded" || doctor.Repo == nil || doctor.Repo.BindingState != "missing" || doctor.Repo.SuggestedRepoID != "fixture-a" {
		t.Fatalf("doctor=%+v", doctor)
	}
	if doctor.SelectedRepoID != "repo-a" || doctor.SuggestedRepoID != "fixture-a" || !reflect.DeepEqual(doctor.AvailableBindings, []string{"fixture-a"}) {
		t.Fatalf("doctor recovery fields=%+v", doctor)
	}
	if len(doctor.Diagnostics) != 1 || doctor.Diagnostics[0].Code != "missing_repository_binding" {
		t.Fatalf("doctor diagnostics=%+v", doctor.Diagnostics)
	}
	if doctor.Cache != nil || doctor.Sync != nil || doctor.Index != nil {
		t.Fatalf("doctor ran derivative probes: %+v", doctor)
	}
	if len(doctorCall.Content) != 1 || !strings.Contains(doctorCall.Content[0].Text, "binding_state=missing") || !strings.Contains(doctorCall.Content[0].Text, "suggested_repo_id=fixture-a") {
		t.Fatalf("doctor content=%+v", doctorCall.Content)
	}

	emptyStore, err := cache.NewInMemorySQLiteStore(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer emptyStore.Close()
	handler = NewRPCHandler(service.New(emptyStore))
	noMatchCall := callTool("repo_status", map[string]any{"repo_id": "ghost"})
	var noMatch repoStatusResult
	decodeStructured(t, noMatchCall, &noMatch)
	if noMatch.BindingState != "missing" || noMatch.SuggestedRepoID != "" || len(noMatch.AvailableBindings) != 0 || len(noMatch.Diagnostics) != 1 {
		t.Fatalf("no-match repo_status=%+v", noMatch)
	}
	if remediation := noMatch.Diagnostics[0].Remediation; !strings.Contains(remediation, "gitcode-mcp repo add") || !strings.Contains(remediation, "--name ghost") {
		t.Fatalf("no-match remediation=%q", remediation)
	}
}

func TestMCPRAGStatusReturnsStructuredContent(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	handler := NewRPCHandler(service.New(store))
	handler.SetRAGStatusProvider(func(_ context.Context, req rag.StatusRequest) (rag.StatusResult, error) {
		if req.RepoID != "fixture-a" || req.ProfileID != "fake-rag" {
			t.Fatalf("unexpected request: %#v", req)
		}
		return rag.StatusResult{
			RepoID: "fixture-a",
			Status: "partial",
			Provider: rag.ProviderStatus{
				ProfileID: "fake-rag",
				Ready:     true,
			},
			Coverage: rag.CoverageStatus{
				TotalChunks:    3,
				EmbeddedChunks: 1,
				MissingChunks:  2,
			},
		}, nil
	})
	id := json.RawMessage(`1`)
	params := json.RawMessage(`{"name":"rag_status","arguments":{"repo_id":"fixture-a","profile":"fake-rag"}}`)
	resp, ok := handler.Handle(context.Background(), request{JSONRPC: "2.0", ID: &id, Method: "tools/call", Params: &params})
	if !ok || resp == nil || resp.Error != nil {
		t.Fatalf("response=%#v ok=%t", resp, ok)
	}
	var result toolCallResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("invalid tool result: %v", err)
	}
	if len(result.Content) != 1 || !strings.Contains(result.Content[0].Text, "rag_status=partial") {
		t.Fatalf("unexpected content: %#v", result.Content)
	}
	raw, _ := json.Marshal(result.StructuredContent)
	var structured rag.StatusResult
	if err := json.Unmarshal(raw, &structured); err != nil {
		t.Fatalf("invalid structured content: %v", err)
	}
	if structured.Status != "partial" || structured.Coverage.TotalChunks != 3 || structured.Coverage.EmbeddedChunks != 1 {
		t.Fatalf("structured=%#v", structured)
	}
}

func TestMCPMaintenancePlanAndApplyKeepCacheSelectionImplicit(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	handler := NewRPCHandlerWithToolAccess(service.New(store), ToolAccessWrite)
	handler.SetMaintenanceProviders(
		func(_ context.Context, req servicectl.MaintenanceSetupRequest) (servicectl.MaintenancePlan, error) {
			if req.RepoID != "fixture-a" || req.SyncMode != "head" || len(req.Collections) != 1 || req.Collections[0] != "issues" {
				t.Fatalf("plan request=%#v", req)
			}
			return servicectl.MaintenancePlan{PlanID: "maintenance-plan-1", RepoID: req.RepoID, Status: "ready", NextAction: "apply"}, nil
		},
		func(_ context.Context, req servicectl.MaintenanceSetupRequest) (servicectl.MaintenanceApplyResult, error) {
			if req.PlanID != "maintenance-plan-1" || req.IdempotencyKey != "apply-1" || !req.Confirmed || req.AllowMachineChange {
				t.Fatalf("apply request=%#v", req)
			}
			return servicectl.MaintenanceApplyResult{PlanID: req.PlanID, RepoID: req.RepoID, Status: "ready"}, nil
		},
	)
	call := func(name, arguments string) response {
		t.Helper()
		id := json.RawMessage(`1`)
		params := json.RawMessage(fmt.Sprintf(`{"name":%q,"arguments":%s}`, name, arguments))
		resp, ok := handler.Handle(context.Background(), request{JSONRPC: "2.0", ID: &id, Method: "tools/call", Params: &params})
		if !ok || resp == nil {
			t.Fatalf("response=%#v ok=%t", resp, ok)
		}
		return *resp
	}
	if resp := call("maintenance_plan", `{"repo_id":"fixture-a","sync":"head","rag":"off","collections":["issues"]}`); resp.Error != nil {
		t.Fatalf("plan error=%#v", resp.Error)
	}
	if resp := call("enable_cache_maintenance", `{"repo_id":"fixture-a","plan_id":"maintenance-plan-1","write_mode":"live","idempotency_key":"apply-1","sync":"head","rag":"off","collections":["issues"]}`); resp.Error != nil {
		t.Fatalf("apply error=%#v", resp.Error)
	}
	def := toolDefinitionByName("maintenance_plan")
	if _, exists := def.InputSchema.Properties["cache_path"]; exists {
		t.Fatal("maintenance_plan accepts arbitrary cache_path")
	}
	def = toolDefinitionByName("enable_cache_maintenance")
	if _, exists := def.InputSchema.Properties["cache_path"]; exists {
		t.Fatal("enable_cache_maintenance accepts arbitrary cache_path")
	}
}

func TestMCPRAGSearchReturnsStructuredContent(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	handler := NewRPCHandler(service.New(store))
	handler.SetRAGSearchProvider(func(_ context.Context, req rag.SearchRequest) (rag.SearchResult, error) {
		if req.RepoID != "fixture-a" || req.Query != "rate limits" || req.ProfileID != "fake-rag" || req.Limit != 2 {
			t.Fatalf("unexpected request: %#v", req)
		}
		return rag.SearchResult{
			RepoID:     "fixture-a",
			Query:      req.Query,
			SearchMode: rag.SearchModeHybridRAG,
			Status:     rag.RAGSearchStatusReady,
			Namespace:  rag.NamespaceStatus{ID: "ns-1", Exists: true, Current: true},
			Coverage:   rag.CoverageStatus{TotalChunks: 3, EmbeddedChunks: 2, MissingChunks: 1},
			Results: []rag.SearchContext{{
				Rank:      1,
				ChunkID:   "chunk-1",
				SourceID:  "ISSUE-1",
				Path:      "issues/1.md",
				LineStart: 7,
				Snippet:   "retry after rate limits",
				Score:     rag.ScoreBreakdown{Hybrid: 0.9, Semantic: 0.8, Lexical: 1},
			}},
		}, nil
	})
	id := json.RawMessage(`1`)
	params := json.RawMessage(`{"name":"rag_search","arguments":{"repo_id":"fixture-a","query":"rate limits","profile":"fake-rag","limit":2}}`)
	resp, ok := handler.Handle(context.Background(), request{JSONRPC: "2.0", ID: &id, Method: "tools/call", Params: &params})
	if !ok || resp == nil || resp.Error != nil {
		t.Fatalf("response=%#v ok=%t", resp, ok)
	}
	var result toolCallResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("invalid tool result: %v", err)
	}
	if len(result.Content) != 1 || !strings.Contains(result.Content[0].Text, "rag_search=ready") || !strings.Contains(result.Content[0].Text, "top=chunk-1") {
		t.Fatalf("unexpected content: %#v", result.Content)
	}
	raw, _ := json.Marshal(result.StructuredContent)
	var structured rag.SearchResult
	if err := json.Unmarshal(raw, &structured); err != nil {
		t.Fatalf("invalid structured content: %v", err)
	}
	if structured.SearchMode != rag.SearchModeHybridRAG || len(structured.Results) != 1 || structured.Results[0].Score.Lexical != 1 {
		t.Fatalf("structured=%#v", structured)
	}
}

func TestMCPRepositoryDocumentationToolsReturnRevisionScopedStructuredContent(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	handler := NewRPCHandler(service.New(store))
	policy := repositorydocs.PolicyResult{RepoID: "fixture-a", CommitOID: strings.Repeat("a", 40), GitStoreRef: "git-store-opaque", Policy: repositorydocs.PolicyResolution{Policy: repositorydocs.BuiltinPolicy(), Source: repositorydocs.PolicySourceBuiltin, Status: repositorydocs.PolicyStatusReady, PolicyHash: "policy-1"}}
	handler.SetRepositoryDocsProviders(
		func(_ context.Context, req repositorydocs.PolicyRequest) (repositorydocs.PolicyResult, error) {
			if req.RepoID != "fixture-a" || req.Revision != "v1" || req.RegistrationID != "" || req.SourceRegistrationID != "" || req.SourceRegistrationGeneration != 0 {
				t.Fatalf("policy req=%#v", req)
			}
			return policy, nil
		},
		func(_ context.Context, req repositorydocs.StatusRequest) (repositorydocs.StatusResult, error) {
			return repositorydocs.StatusResult{PolicyResult: policy, RevisionSets: []cache.RepositoryDocRevisionSet{{RepoID: req.RepoID, ID: "set-1", State: cache.RepoDocSetReady}}}, nil
		},
		func(_ context.Context, req repositorydocs.SearchRequest) (repositorydocs.SearchResult, error) {
			if req.Mode != repositorydocs.SearchModeFullText || req.Query != "offline" {
				t.Fatalf("search req=%#v", req)
			}
			return repositorydocs.SearchResult{
				RepoID: req.RepoID, CorpusKind: "repository_docs", Query: req.Query,
				EffectiveRevision: policy.CommitOID, Mode: req.Mode, RequestedMode: req.Mode, EffectiveMode: req.Mode, Authority: "git",
				Hits: []repositorydocs.SearchHit{{
					Rank: 1, ChunkID: "chunk-1", Snippet: "offline",
					Citation: repositorydocs.Citation{Authority: "git", CommitOID: policy.CommitOID, BlobOID: strings.Repeat("b", 40), Path: "docs/guide.md", LineStart: 1, LineEnd: 1, RawSliceDigest: "digest"},
				}},
			}, nil
		},
	)
	call := func(name, arguments string) toolCallResult {
		t.Helper()
		id := json.RawMessage(`1`)
		params := json.RawMessage(fmt.Sprintf(`{"name":%q,"arguments":%s}`, name, arguments))
		resp, ok := handler.Handle(context.Background(), request{JSONRPC: "2.0", ID: &id, Method: "tools/call", Params: &params})
		if !ok || resp == nil || resp.Error != nil {
			t.Fatalf("%s response=%#v", name, resp)
		}
		var result toolCallResult
		if err := json.Unmarshal(resp.Result, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	var gotPolicy repositorydocs.PolicyResult
	decodeStructured(t, call("repository_docs_policy", `{"repo_id":"fixture-a","revision":"v1"}`), &gotPolicy)
	if gotPolicy.CommitOID != policy.CommitOID || gotPolicy.GitStoreRef != "git-store-opaque" {
		t.Fatalf("policy=%#v", gotPolicy)
	}
	var gotStatus repositorydocs.StatusResult
	decodeStructured(t, call("repository_docs_status", `{"repo_id":"fixture-a"}`), &gotStatus)
	if len(gotStatus.RevisionSets) != 1 {
		t.Fatalf("status=%#v", gotStatus)
	}
	var gotSearch repositorydocs.SearchResult
	decodeStructured(t, call("repository_docs_search", `{"repo_id":"fixture-a","query":"offline","mode":"fulltext"}`), &gotSearch)
	if len(gotSearch.Hits) != 1 || gotSearch.RequestedMode != repositorydocs.SearchModeFullText || gotSearch.EffectiveMode != repositorydocs.SearchModeFullText || gotSearch.Authority != "git" || gotSearch.Hits[0].Citation.Path != "docs/guide.md" {
		t.Fatalf("search=%#v", gotSearch)
	}
}

func TestMCPRepositoryDocumentationRejectsPartialAuthoritySelector(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	handler := NewRPCHandler(service.New(store))
	for _, arguments := range []string{
		`{"repo_id":"fixture-a","registration_id":"reg-a"}`,
		`{"repo_id":"fixture-a","source_registration_id":"source-a"}`,
		`{"repo_id":"fixture-a","registration_id":"reg-a","source_registration_id":"source-a"}`,
	} {
		id := json.RawMessage(`1`)
		params := json.RawMessage(fmt.Sprintf(`{"name":"repository_docs_status","arguments":%s}`, arguments))
		resp, ok := handler.Handle(context.Background(), request{JSONRPC: "2.0", ID: &id, Method: "tools/call", Params: &params})
		if !ok || resp == nil || resp.Error == nil || resp.Error.Data == nil {
			t.Fatalf("arguments=%s response=%#v", arguments, resp)
		}
		if resp.Error.Data.Code != "repository_docs_source_selector_required" || !strings.Contains(resp.Error.Data.Remediation, "repository_docs_sources") {
			t.Fatalf("arguments=%s error=%+v", arguments, resp.Error.Data)
		}
	}
}

func TestRepositoryDocsRPCDiagnosticsAreActionable(t *testing.T) {
	tests := []struct {
		code string
		want string
	}{
		{code: "repository_docs_maintenance_registration_required", want: "sync=off and rag=off"},
		{code: "repository_docs_registration_not_found", want: "repo-docs register"},
		{code: "repository_docs_registration_disabled", want: "enable_cache_maintenance"},
		{code: "repository_docs_source_ambiguous", want: "repository_docs_sources"},
		{code: "repository_docs_source_generation_conflict", want: "current opaque source selector"},
	}
	for _, tt := range tests {
		t.Run(tt.code, func(t *testing.T) {
			data := classifyDomainError(servicectl.RPCDomainError{Code: tt.code, Message: "private daemon detail"}, domainErrorContext{Operation: "repository_docs_search", RepoID: "owner/repo", Subsystem: "service"})
			if data.Code != tt.code || data.Message == "" || !strings.Contains(data.Remediation, tt.want) {
				t.Fatalf("diagnostic=%+v", data)
			}
			if title := domainErrorTitle(data.Code); title != "Repository documentation authority unavailable" {
				t.Fatalf("title=%q", title)
			}
		})
	}
}

func TestMCPServiceJobAttachAndCancelUseCoordinatorLifecycle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	jobs := servicectl.NewJobManager("")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	errCh := make(chan error, 1)
	go func() {
		errCh <- (servicectl.RPCServer{Jobs: jobs}).Serve(ctx, listener)
	}()
	client := &servicectl.RPCClient{Network: "tcp", Address: listener.Addr().String()}

	call := func(method, arguments string) (response, toolCallResult) {
		t.Helper()
		var output bytes.Buffer
		server := &Server{writer: &output, stderr: io.Discard, serviceClient: func() (*servicectl.RPCClient, error) { return client, nil }}
		id := json.RawMessage(`1`)
		switch method {
		case "attach":
			server.callServiceJobAttach(context.Background(), &id, json.RawMessage(arguments))
		case "cancel":
			server.callServiceJobCancel(context.Background(), &id, json.RawMessage(arguments))
		default:
			t.Fatalf("unknown test method %q", method)
		}
		var rpcResponse response
		if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &rpcResponse); err != nil {
			t.Fatalf("decode response %q: %v", output.String(), err)
		}
		var result toolCallResult
		if rpcResponse.Error == nil {
			if err := json.Unmarshal(rpcResponse.Result, &result); err != nil {
				t.Fatal(err)
			}
		}
		return rpcResponse, result
	}

	finishing, err := jobs.StartFake(context.Background(), servicectl.StartFakeJobRequest{Steps: 2, IntervalMS: 2})
	if err != nil {
		t.Fatal(err)
	}
	rpcResponse, attached := call("attach", fmt.Sprintf(`{"job_id":%q,"wait_seconds":2}`, finishing.ID))
	if rpcResponse.Error != nil {
		t.Fatalf("attach error=%#v", rpcResponse.Error)
	}
	var attachResult serviceJobAttachResult
	decodeStructured(t, attached, &attachResult)
	if attachResult.TimedOut || attachResult.Job.ID != finishing.ID || attachResult.Job.Status != servicectl.JobStatusSucceeded || len(attachResult.Job.Progress) == 0 {
		t.Fatalf("attach=%#v", attachResult)
	}

	cancellable, err := jobs.StartFake(context.Background(), servicectl.StartFakeJobRequest{Steps: 100, IntervalMS: 20})
	if err != nil {
		t.Fatal(err)
	}
	rpcResponse, cancelled := call("cancel", fmt.Sprintf(`{"job_id":%q,"write_mode":"live"}`, cancellable.ID))
	if rpcResponse.Error != nil {
		t.Fatalf("cancel error=%#v", rpcResponse.Error)
	}
	var cancelledJob servicectl.Job
	decodeStructured(t, cancelled, &cancelledJob)
	if cancelledJob.ID != cancellable.ID || cancelledJob.Status != servicectl.JobStatusCancelled {
		t.Fatalf("cancelled job=%#v", cancelledJob)
	}

	rpcResponse, _ = call("cancel", fmt.Sprintf(`{"job_id":%q,"write_mode":"dry-run"}`, cancellable.ID))
	if rpcResponse.Error == nil || rpcResponse.Error.Code != -32602 {
		t.Fatalf("cancel without live write mode response=%#v", rpcResponse)
	}
	cancel()
	select {
	case serveErr := <-errCh:
		if serveErr != nil {
			t.Fatal(serveErr)
		}
	case <-time.After(time.Second):
		t.Fatal("service RPC server did not stop")
	}
}

func TestServiceJobSummaryTextIncludesPublicDurableSyncState(t *testing.T) {
	now := time.Date(2026, 9, 1, 3, 0, 0, 0, time.UTC)
	text := serviceJobSummaryText(servicectl.Job{ID: "job-public", Status: servicectl.JobStatusRunning, Completed: 4, Steps: 10, SyncHealth: servicectl.SyncHealthPartialRetrying, SyncCollections: []servicectl.SyncCollectionView{{Collection: "issues", Outcome: servicectl.SyncCollectionSuccess, Attempt: 1, RetryBudget: 4}, {Collection: "wiki", Outcome: servicectl.SyncCollectionRetryScheduled, ErrorClass: "provider_timeout", Attempt: 2, RetryBudget: 4}}, SyncStage: &servicectl.SyncStageView{
		StageRef: "stage-public", CacheRef: "cache-public", Collection: "issues", Phase: servicectl.SyncStageWaitingCommit,
		Fetched: 10, Staged: 10, StagedBytes: 4096, Attempt: 3, RetryBudget: 6, RetryAfter: now,
		BlockerClass: "cache_busy", BlockingOp: "rag-index", BlockingJobRef: "job-blocker",
	}})
	for _, want := range []string{"job_id=job-public", "sync_health=partial/retrying", "sync_collections=[issues:success:1/4,wiki:retry_scheduled:2/4:provider_timeout]", "sync_phase=waiting_commit", "sync_stage_ref=stage-public", "sync_cache_ref=cache-public", "sync_staged_bytes=4096", "sync_retry=3/6", "sync_blocking_job_ref=job-blocker"} {
		if !strings.Contains(text, want) {
			t.Fatalf("summary missing %q: %s", want, text)
		}
	}
	for _, forbidden := range []string{"/Users/", "private source body", "idempotency_key", "checksum"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("summary contains %q: %s", forbidden, text)
		}
	}
}

func TestMCPServiceJobTerminalIncludesSuperseded(t *testing.T) {
	for _, status := range []string{
		servicectl.JobStatusSucceeded,
		servicectl.JobStatusSuperseded,
		servicectl.JobStatusFailed,
		servicectl.JobStatusCancelled,
		servicectl.JobStatusInterrupted,
	} {
		if !serviceJobTerminal(status) {
			t.Fatalf("status %q must terminate attach", status)
		}
	}
	if serviceJobTerminal(servicectl.JobStatusRunning) {
		t.Fatal("running job must not terminate attach")
	}
}

func TestMCPSearchSourcesDefaultsToSourceOrientedHybrid(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	svc := service.New(store)
	svc.SetRAGSearchProvider(func(_ context.Context, req rag.SearchRequest) (rag.SearchResult, error) {
		if req.Query != "conceptual daemon lifetime" {
			t.Fatalf("request=%#v", req)
		}
		return rag.SearchResult{Status: rag.RAGSearchStatusReady, Namespace: rag.NamespaceStatus{ID: "ns-1", Exists: true, Current: true}, Coverage: rag.CoverageStatus{TotalChunks: 3, EmbeddedChunks: 3}, Results: []rag.SearchContext{
			{ChunkID: "issue-a", SourceID: "ISSUE-42", LineStart: 1, LineEnd: 1, Snippet: "daemon lifetime evidence", Score: rag.ScoreBreakdown{Semantic: .95}},
			{ChunkID: "issue-b", SourceID: "ISSUE-42", LineStart: 2, LineEnd: 2, Snippet: "same source second chunk", Score: rag.ScoreBreakdown{Semantic: .90}},
		}}, nil
	})
	handler := NewRPCHandler(svc)
	id := json.RawMessage(`1`)
	params := json.RawMessage(`{"name":"search_sources","arguments":{"repo_id":"fixture-a","query":"conceptual daemon lifetime"}}`)
	resp, ok := handler.Handle(context.Background(), request{JSONRPC: "2.0", ID: &id, Method: "tools/call", Params: &params})
	if !ok || resp == nil || resp.Error != nil {
		t.Fatalf("response=%#v ok=%t", resp, ok)
	}
	var result toolCallResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(result.StructuredContent)
	var structured service.SearchSourcesResult
	if err := json.Unmarshal(raw, &structured); err != nil {
		t.Fatal(err)
	}
	if structured.RequestedMode != service.SearchModeHybrid || structured.EffectiveMode != service.SearchModeHybrid || len(structured.Results) != 1 || len(structured.Results[0].Citations) != 2 {
		t.Fatalf("structured=%#v", structured)
	}
	if len(result.Content) != 1 || !strings.Contains(result.Content[0].Text, "requested_mode: hybrid effective_mode: hybrid") {
		t.Fatalf("content=%#v", result.Content)
	}
}

func TestMCPErrorOutputCanonicalFailureClass(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "SCN-MCP-ERROR-OUTPUT-401", err: service.ErrSyncFailure{Mode: "live_auth_failure", Target: "issue:*", Cause: gitcode.ErrAuthExpired{Endpoint: "/api/v5/repos/owner/repo/issues", Status: http.StatusUnauthorized}}, want: string(diagnostics.CodeAPIFailure)},
		{name: "SCN-MCP-ERROR-OUTPUT-400", err: gitcode.ErrAPIValidation{Endpoint: "/api/v5/repos/owner/repo/issues", Status: http.StatusBadRequest}, want: string(diagnostics.CodeAPIFailure)},
		{name: "SCN-MCP-ERROR-OUTPUT-404", err: service.ErrSyncFailure{Mode: "remote_not_found", Target: "issue:404", Cause: gitcode.ErrRemoteNotFound{Endpoint: "/api/v5/repos/owner/repo/issues/404", Alias: "issue:404"}}, want: string(diagnostics.CodeAPIFailure)},
		{name: "SCN-MCP-ERROR-OUTPUT-409", err: service.ErrSyncFailure{Mode: "conflict", Target: "issue:7", Cause: gitcode.ErrConflict{Endpoint: "/api/v5/repos/owner/repo/issues/7", Status: http.StatusConflict}}, want: string(diagnostics.CodeAPIFailure)},
		{name: "SCN-MCP-ERROR-OUTPUT-413", err: service.ErrSyncFailure{Mode: "payload_too_large", Target: "issue:*", PayloadSource: "remote_status", Cause: gitcode.ErrPayloadTooLarge{Endpoint: "/api/v5/repos/owner/repo/issues", Limit: 5, Size: 6, Source: "remote_status"}}, want: string(diagnostics.CodeAPIFailure)},
		{name: "SCN-MCP-ERROR-OUTPUT-429", err: service.ErrSyncFailure{Mode: "rate_limited", Target: "issue:*", Cause: gitcode.ErrRateLimited{Endpoint: "/api/v5/repos/owner/repo/issues", Attempts: 1}}, want: string(diagnostics.CodeAPIFailure)},
		{name: "SCN-MCP-ERROR-OUTPUT-MALFORMED-JSON", err: gitcode.ErrPartialResponse{Endpoint: "/api/v5/repos/owner/repo/issues", Message: "malformed JSON"}, want: string(diagnostics.CodeSchemaDecode)},
		{name: "SCN-MCP-ERROR-OUTPUT-SCHEMA-MISMATCH", err: &gitcode.ErrSchemaDecode{Field: "number", Message: "number is required"}, want: string(diagnostics.CodeSchemaDecode)},
		{name: "SCN-MCP-ERROR-OUTPUT-PARTIAL-RESPONSE", err: service.ErrSyncFailure{Mode: "partial_response", Target: "issue:*", Cause: gitcode.ErrPartialResponse{Endpoint: "/api/v5/repos/owner/repo/issues", Expected: 10, Got: 5}}, want: string(diagnostics.CodeSchemaDecode)},
		{name: "SCN-MCP-ERROR-OUTPUT-LOCAL-BODY-LIMIT", err: service.ErrWriteFailure{Code: "write_provider_error", PayloadSource: "local_body_limit", Cause: gitcode.ErrPayloadTooLarge{Endpoint: "/api/v5/repos/owner/repo/issues", Limit: 5, Size: 6, Source: "local_body_limit"}}, want: string(diagnostics.CodeSchemaDecode)},
		{name: "SCN-MCP-ERROR-OUTPUT-TIMEOUT", err: service.ErrSyncFailure{Mode: "network_timeout", Target: "issue:*", Cause: gitcode.ErrNetworkUnavailable{Endpoint: "/api/v5/repos/owner/repo/issues", Attempts: 1}}, want: string(diagnostics.CodeLiveTransportFailure)},
		{name: "SCN-MCP-ERROR-OUTPUT-500", err: gitcode.ErrNetworkUnavailable{Endpoint: "/api/v5/repos/owner/repo/issues", Status: http.StatusInternalServerError, Attempts: 1}, want: string(diagnostics.CodeLiveTransportFailure)},
		{name: "SCN-MCP-ERROR-OUTPUT-DISCUSSION-REPLY", err: service.ErrWriteFailure{Code: "discussion_reply_unavailable", Cause: gitcode.ErrDiscussionReplyUnavailable{DiscussionID: "comment:301", ParentCommentID: "301"}}, want: string(diagnostics.CodeDiscussionReplyUnavailable)},
		{name: "SCN-MCP-ERROR-OUTPUT-WRITE-AMBIGUOUS", err: service.ErrWriteFailure{Code: "write_ambiguous_remote"}, want: string(diagnostics.CodeWriteAmbiguousRemote)},
		{name: "SCN-MCP-ERROR-OUTPUT-WRITE-READBACK", err: service.ErrWriteFailure{Code: "write_ambiguous_readback_failed"}, want: string(diagnostics.CodeWriteAmbiguousReadback)},
		{name: "SCN-MCP-ERROR-OUTPUT-WRITE-CONFLICT", err: service.ErrWriteFailure{Code: "write_conflict"}, want: string(diagnostics.CodeWriteConflict)},
		{name: "SCN-MCP-ERROR-OUTPUT-PARENT-PR-NOT-CACHED", err: service.ErrParentPRNotCached{RepoID: "fixture-a", Number: 7}, want: string(diagnostics.CodeParentPRNotCached)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			id := json.RawMessage(`"SCN-MCP-ERROR-OUTPUT-01"`)
			srv := &Server{writer: &out, stderr: io.Discard}
			srv.writeDomainError(&id, tt.err)
			var resp response
			if err := json.Unmarshal(bytesTrimSpace(out.Bytes()), &resp); err != nil {
				t.Fatalf("decode response: %v body=%q", err, out.String())
			}
			if resp.Error == nil || resp.Error.Data == nil {
				t.Fatalf("response missing error data: %#v", resp)
			}
			if resp.Error.Data.FailureClass != tt.want {
				t.Fatalf("failure_class=%q want %s body=%q", resp.Error.Data.FailureClass, tt.want, out.String())
			}
		})
	}
}

func TestMCPOperationalErrorContracts(t *testing.T) {
	ctx := context.Background()
	store := populatedStore(t)
	defer store.Close()
	base := service.New(store)

	call := func(t *testing.T, handler *RPCHandler, name string, arguments map[string]any) *rpcError {
		t.Helper()
		params, err := json.Marshal(map[string]any{"name": name, "arguments": arguments})
		if err != nil {
			t.Fatal(err)
		}
		id := json.RawMessage(`"operational-error"`)
		raw := json.RawMessage(params)
		resp, ok := handler.Handle(ctx, request{JSONRPC: "2.0", ID: &id, Method: "tools/call", Params: &raw})
		if !ok || resp == nil || resp.Error == nil || resp.Error.Data == nil {
			t.Fatalf("response=%#v ok=%t", resp, ok)
		}
		if resp.Error.Code != -32000 || resp.Error.Message == "Server error" || resp.Error.Data.FailureClass == "" || resp.Error.Data.Remediation == "" {
			t.Fatalf("error contract=%#v", resp.Error)
		}
		return resp.Error
	}

	t.Run("cache_status missing binding", func(t *testing.T) {
		rpcErr := call(t, NewRPCHandler(base), "cache_status", map[string]any{"repo_id": "missing/repo"})
		if rpcErr.Data.Code != "missing_repository_binding" || rpcErr.Data.FailureClass != "missing_repository_binding" || rpcErr.Data.Operation != "cache_status" || rpcErr.Data.RepoID != "missing/repo" {
			t.Fatalf("error=%#v", rpcErr)
		}
	})

	t.Run("repo-scoped read includes operation and repo", func(t *testing.T) {
		rpcErr := call(t, NewRPCHandler(base), "get_source", map[string]any{"repo_id": "fixture-a", "id": "MISSING"})
		if rpcErr.Data.Code != "not_found" || rpcErr.Data.Operation != "get_source" || rpcErr.Data.RepoID != "fixture-a" {
			t.Fatalf("error=%#v", rpcErr)
		}
	})

	t.Run("invalid api base keeps specialized diagnostic code", func(t *testing.T) {
		var out bytes.Buffer
		id := json.RawMessage(`"invalid-api-base"`)
		srv := &Server{writer: &out, stderr: io.Discard}
		srv.writeOperationalError(&id, service.ErrInvalidQuery{Field: "api_base_url", Message: "invalid live endpoint"}, domainErrorContext{Operation: "sync_live", RepoID: "fixture-a"})
		var resp response
		if err := json.Unmarshal(bytesTrimSpace(out.Bytes()), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Error == nil || resp.Error.Data == nil || resp.Error.Data.Code != "invalid_api_base_url" || resp.Error.Data.FailureClass != "invalid_api_base_url" || resp.Error.Data.RepoID != "fixture-a" {
			t.Fatalf("response=%s", out.Bytes())
		}
	})

	t.Run("stale_index_report schema blocked", func(t *testing.T) {
		compat := cache.VersionCompatibility{DetectedVersion: 99, ExpectedVersion: cache.CurrentSchemaVersion(), Remediation: "run a supported cache migration"}
		svc := &operationalErrorService{serviceInterface: base, staleIndexErr: &cache.SchemaVersionError{Compat: compat}}
		rpcErr := call(t, NewRPCHandler(svc), "stale_index_report", map[string]any{"repo_id": "fixture-a"})
		if rpcErr.Data.Code != "cache_schema_blocked" || rpcErr.Data.FailureClass != "cache_schema_blocked" || rpcErr.Data.Operation != "stale_index_report" || !strings.Contains(rpcErr.Data.Message, "detected=99") {
			t.Fatalf("error=%#v", rpcErr)
		}
	})

	t.Run("cache_status corruption is sanitized", func(t *testing.T) {
		svc := &operationalErrorService{serviceInterface: base, cacheStatusErr: cache.ErrCacheCorruption{Path: "/secret/cache.db", Detail: "credential-shaped detail"}}
		rpcErr := call(t, NewRPCHandler(svc), "cache_status", map[string]any{"repo_id": "fixture-a"})
		raw, _ := json.Marshal(rpcErr)
		if rpcErr.Data.Code != "cache_corruption" || rpcErr.Data.FailureClass != "cache_corruption" || bytes.Contains(raw, []byte("/secret/cache.db")) || bytes.Contains(raw, []byte("credential-shaped")) {
			t.Fatalf("error=%s", raw)
		}
	})

	t.Run("service_status unavailable is sanitized", func(t *testing.T) {
		var out bytes.Buffer
		id := json.RawMessage(`"service-status"`)
		srv := &Server{writer: &out, stderr: io.Discard, serviceClient: func() (*servicectl.RPCClient, error) {
			return nil, &net.OpError{Op: "dial", Net: "unix", Err: errors.New("/secret/service.sock")}
		}}
		srv.callServiceStatus(ctx, &id, json.RawMessage(`{}`))
		var resp response
		if err := json.Unmarshal(bytesTrimSpace(out.Bytes()), &resp); err != nil {
			t.Fatal(err)
		}
		raw := out.Bytes()
		if resp.Error == nil || resp.Error.Data == nil || resp.Error.Data.Code != "service_unavailable" || resp.Error.Data.FailureClass != "service_unavailable" || resp.Error.Data.Operation != "service_status" || bytes.Contains(raw, []byte("/secret/service.sock")) {
			t.Fatalf("response=%s", raw)
		}
	})

	t.Run("service_jobs preserves typed RPC code", func(t *testing.T) {
		var out bytes.Buffer
		id := json.RawMessage(`"service-jobs"`)
		srv := &Server{writer: &out, stderr: io.Discard, serviceClient: func() (*servicectl.RPCClient, error) {
			return nil, servicectl.RPCDomainError{Code: "job_store_unavailable", Message: "job store unavailable"}
		}}
		srv.callServiceJobs(ctx, &id, json.RawMessage(`{}`))
		var resp response
		if err := json.Unmarshal(bytesTrimSpace(out.Bytes()), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Error == nil || resp.Error.Data == nil || resp.Error.Data.Code != "job_store_unavailable" || resp.Error.Data.FailureClass != "job_store_unavailable" || resp.Error.Data.Operation != "service_jobs" {
			t.Fatalf("response=%s", out.Bytes())
		}
	})

	t.Run("unknown failure is internal error, not sync required", func(t *testing.T) {
		var out bytes.Buffer
		id := json.RawMessage(`"unknown"`)
		srv := &Server{writer: &out, stderr: io.Discard}
		srv.writeDomainError(&id, errors.New("private implementation detail"))
		var resp response
		if err := json.Unmarshal(bytesTrimSpace(out.Bytes()), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Error == nil || resp.Error.Data == nil || resp.Error.Data.Code != "internal_error" || resp.Error.Data.FailureClass != "internal_error" || strings.Contains(out.String(), "sync_required") || strings.Contains(out.String(), "private implementation detail") {
			t.Fatalf("response=%s", out.Bytes())
		}
	})
}

type operationalErrorService struct {
	serviceInterface
	cacheStatusErr error
	staleIndexErr  error
}

func (s *operationalErrorService) CacheStatus(context.Context, service.CacheStatusRequest) (service.CacheStatusResult, error) {
	return service.CacheStatusResult{}, s.cacheStatusErr
}

func (s *operationalErrorService) StaleIndex(context.Context, service.StaleIndexRequest) (service.StaleIndexResult, error) {
	return service.StaleIndexResult{}, s.staleIndexErr
}

func TestMCPParentPRNotCachedIncludesTargetedRemediation(t *testing.T) {
	var out bytes.Buffer
	id := json.RawMessage(`"parent-preflight"`)
	srv := &Server{writer: &out, stderr: io.Discard}
	srv.writeDomainError(&id, service.ErrParentPRNotCached{RepoID: "fixture-a", Number: 7})

	var resp response
	if err := json.Unmarshal(bytesTrimSpace(out.Bytes()), &resp); err != nil {
		t.Fatalf("decode response: %v body=%q", err, out.String())
	}
	if resp.Error == nil || resp.Error.Data == nil {
		t.Fatalf("response missing error data: %#v", resp)
	}
	data := resp.Error.Data
	if data.Code != "parent_pr_not_cached" || data.RepoID != "fixture-a" || !strings.Contains(data.Remediation, `sync_live with repo_id="fixture-a", pulls=true, remote_alias="pr:7"`) || !strings.Contains(data.Remediation, "CLI fallback: gitcode-mcp sync --repo 'fixture-a' --pulls --input 'pr:7'") {
		t.Fatalf("error data=%#v", data)
	}
}

func TestMCPDiscussionReplyUnavailableRecordsLiveReadAttempt(t *testing.T) {
	err := service.ErrWriteFailure{Code: "discussion_reply_unavailable", Cause: gitcode.ErrDiscussionReplyUnavailable{DiscussionID: "comment:301", ParentCommentID: "301"}}
	diagnostic, ok := mcpDiagnostic(err)
	if !ok || diagnostic.Code != diagnostics.CodeDiscussionReplyUnavailable || !diagnostic.HTTPAttempted {
		t.Fatalf("diagnostic=%+v ok=%t", diagnostic, ok)
	}
}

func TestIntegration(t *testing.T) {
	store := populatedStore(t)
	svc := service.New(store)
	defer store.Close()

	srv, r, w, stderr := newPipeServer(svc)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = srv.Serve()
	}()

	sendAndRecv := func(t *testing.T, req any) json.RawMessage {
		t.Helper()
		b, _ := json.Marshal(req)
		_, _ = r.Write(append(b, '\n'))
		line, err := readLine(w)
		if err != nil {
			t.Fatalf("read response: %v (stderr: %s)", err, stderr.String())
		}
		return line
	}

	initReq := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize"}
	initResp := sendAndRecv(t, initReq)
	var initR response
	if err := json.Unmarshal(initResp, &initR); err != nil {
		t.Fatalf("decode initialize response: %v", err)
	}
	if initR.Error != nil {
		t.Fatalf("initialize error: %+v", initR.Error)
	}
	var ir initResult
	if err := json.Unmarshal(initR.Result, &ir); err != nil {
		t.Fatalf("decode init result: %v", err)
	}
	if ir.ProtocolVersion != "2024-11-05" {
		t.Fatalf("protocolVersion = %q, want %q", ir.ProtocolVersion, "2024-11-05")
	}
	if ir.Capabilities.Tools.ListChanged != false {
		t.Fatalf("tools.listChanged = %v, want false", ir.Capabilities.Tools.ListChanged)
	}
	if ir.ServerInfo.Name != "gitcode-mcp" || ir.ServerInfo.Version != buildinfo.Current().Version {
		t.Fatalf("serverInfo = %+v", ir.ServerInfo)
	}

	toolsReq := map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"}
	toolsResp := sendAndRecv(t, toolsReq)
	var toolsR response
	if err := json.Unmarshal(toolsResp, &toolsR); err != nil {
		t.Fatalf("decode tools/list response: %v", err)
	}
	if toolsR.Error != nil {
		t.Fatalf("tools/list error: %+v", toolsR.Error)
	}
	var tls toolsListResult
	if err := json.Unmarshal(toolsR.Result, &tls); err != nil {
		t.Fatalf("decode tools/list result: %v", err)
	}
	expectedNames := expectedToolNamesForAccess(ToolAccessRead)
	if len(tls.Tools) != len(expectedNames) {
		t.Fatalf("tools count = %d, want %d: %+v", len(tls.Tools), len(expectedNames), tls.Tools)
	}
	registry := srv.toolRegistry()
	if len(registry) != len(toolListOrder) {
		t.Fatalf("registry count = %d, want %d", len(registry), len(toolListOrder))
	}
	seen := map[string]bool{}
	for i, want := range expectedNames {
		if tls.Tools[i].Name != want {
			t.Fatalf("tool[%d].Name = %q, want %q", i, tls.Tools[i].Name, want)
		}
		if seen[tls.Tools[i].Name] {
			t.Fatalf("duplicate tool listed: %s", tls.Tools[i].Name)
		}
		if want == "search_sources" && (!strings.Contains(tls.Tools[i].Description, "hybrid") || !strings.Contains(tls.Tools[i].Description, "full_text")) {
			t.Fatalf("search_sources description should state hybrid/full_text contract: %q", tls.Tools[i].Description)
		}
		if want == "search_chunks" && (!strings.Contains(tls.Tools[i].Description, "full-text") || !strings.Contains(tls.Tools[i].Description, "not fuzzy")) {
			t.Fatalf("search_chunks description should state full-text/not fuzzy contract: %q", tls.Tools[i].Description)
		}
		seen[tls.Tools[i].Name] = true
		if _, ok := registry[tls.Tools[i].Name]; !ok {
			t.Fatalf("listed tool %q is not callable", tls.Tools[i].Name)
		}
	}

	resolveReq := map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "resolve_id",
			"arguments": map[string]any{"repo_id": "fixture-a", "id": "DOC-123"},
		},
	}
	resolveResp := sendAndRecv(t, resolveReq)
	var resolveR response
	if err := json.Unmarshal(resolveResp, &resolveR); err != nil {
		t.Fatalf("decode resolve_id response: %v", err)
	}
	if resolveR.Error != nil {
		t.Fatalf("resolve_id error: %+v", resolveR.Error)
	}
	var tc toolCallResult
	if err := json.Unmarshal(resolveR.Result, &tc); err != nil {
		t.Fatalf("decode resolve_id result: %v", err)
	}
	if len(tc.Content) == 0 {
		t.Fatalf("resolve_id content is empty")
	}
	scRaw, _ := json.Marshal(tc.StructuredContent)
	var resolved service.ResolvedID
	if err := json.Unmarshal(scRaw, &resolved); err != nil {
		t.Fatalf("decode resolve_id structuredContent: %v", err)
	}
	if resolved.ID == "" || resolved.Path == "" {
		t.Fatalf("resolve_id missing fields: %+v", resolved)
	}

	r.Close()
	wg.Wait()
}

func TestMCPBlockedWriteBoundary(t *testing.T) {
	t.Setenv("GITCODE_TOKEN", "")
	providerCalls := 0
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providerCalls++
		w.WriteHeader(http.StatusTeapot)
	}))
	defer provider.Close()

	store := populatedStore(t)
	svc := service.New(store)
	defer store.Close()

	srv, r, w, stderr := newPipeServer(svc)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = srv.Serve()
	}()

	send := func(req map[string]any) {
		t.Helper()
		b, _ := json.Marshal(req)
		_, _ = r.Write(append(b, '\n'))
	}

	assertUnsupportedError := func(name string, raw json.RawMessage) {
		t.Helper()
		var resp response
		if err := json.Unmarshal(raw, &resp); err != nil {
			t.Fatalf("%s: decode response: %v", name, err)
		}
		if resp.Error == nil {
			t.Fatalf("%s: expected error, got success", name)
		}
		if resp.Error.Code != -32601 {
			t.Fatalf("%s: error.code = %d, want -32601", name, resp.Error.Code)
		}
		if resp.Error.Data == nil {
			t.Fatalf("%s: error.data is nil", name)
		}
		if resp.Error.Data.Code != "unsupported_capability" {
			t.Fatalf("%s: errorData.Code = %q, want unsupported_capability", name, resp.Error.Data.Code)
		}
	}

	// tools/list remains read/cache-only (no write tools advertised)
	t.Run("tools/list unchanged", func(t *testing.T) {
		send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
		line, err := readLine(w)
		if err != nil {
			t.Fatalf("read response: %v (stderr: %s)", err, stderr.String())
		}
		var resp response
		if err := json.Unmarshal(line, &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Error != nil {
			t.Fatalf("tools/list error: %+v", resp.Error)
		}
		var tls toolsListResult
		if err := json.Unmarshal(resp.Result, &tls); err != nil {
			t.Fatal(err)
		}
		blocked := map[string]bool{
			"sync_live": false, "index_repo": false,
			"add_issue_comment": false, "update_issue_comment": false, "update_issue": false,
			"create_pr": false, "update_pr": false, "add_pr_comment": false, "add_pr_review_comment": false, "reply_pr_review_comment": false, "link_pr_issue": false,
			"create_issue": false, "add_comment": false,
			"create_page": false, "update_page": false, "delete_page": false, "add_label": false,
			"create-issue": false, "update-issue": false, "add-label": false,
			"create-page": false, "update-page": false,
		}
		for _, tool := range tls.Tools {
			if _, ok := blocked[tool.Name]; ok {
				t.Fatalf("blocked write tool %q appears in tools/list", tool.Name)
			}
		}
	})

	// scenario blocked-write-canonical-5
	t.Run("blocked write canonical 5", func(t *testing.T) {
		policyBlocked := []string{"create_issue", "create_page", "update_page", "delete_page", "add_label"}
		for i, name := range policyBlocked {
			send(map[string]any{
				"jsonrpc": "2.0",
				"id":      100 + i,
				"method":  "tools/call",
				"params":  map[string]any{"name": name, "arguments": map[string]any{"repo_id": "fixture-a"}},
			})
			line, err := readLine(w)
			if err != nil {
				t.Fatalf("%s: read response: %v", name, err)
			}
			var resp response
			if err := json.Unmarshal(line, &resp); err != nil {
				t.Fatalf("%s: decode response: %v", name, err)
			}
			if resp.Error == nil || resp.Error.Data == nil || resp.Error.Data.Code != "tool_disabled_by_policy" {
				t.Fatalf("%s: expected tool_disabled_by_policy, got %+v", name, resp.Error)
			}
		}

		unsupported := []string{"add_comment", "create-page", "update-page"}
		for i, name := range unsupported {
			send(map[string]any{
				"jsonrpc": "2.0",
				"id":      110 + i,
				"method":  "tools/call",
				"params":  map[string]any{"name": name, "arguments": map[string]any{"repo_id": "fixture-a"}},
			})
			line, err := readLine(w)
			if err != nil {
				t.Fatalf("%s: read response: %v", name, err)
			}
			assertUnsupportedError(name, line)
		}
	})

	if providerCalls != 0 {
		t.Fatalf("unsupported write tools made %d provider calls", providerCalls)
	}

	// read tool parity — existing read tools still work
	t.Run("read tool parity", func(t *testing.T) {
		readCalls := []struct {
			name string
			args map[string]any
		}{
			{"search_sources", map[string]any{"repo_id": "fixture-a", "query": "parity"}},
			{"get_source", map[string]any{"repo_id": "fixture-a", "id": "DOC-123"}},
			{"list_sources", map[string]any{"repo_id": "fixture-a"}},
		}
		for _, rc := range readCalls {
			send(map[string]any{
				"jsonrpc": "2.0",
				"id":      rc.name,
				"method":  "tools/call",
				"params":  map[string]any{"name": rc.name, "arguments": rc.args},
			})
			line, err := readLine(w)
			if err != nil {
				t.Fatalf("%s: read response: %v (stderr: %s)", rc.name, err, stderr.String())
			}
			var resp response
			if err := json.Unmarshal(line, &resp); err != nil {
				t.Fatalf("%s: decode response: %v", rc.name, err)
			}
			if resp.Error != nil {
				t.Fatalf("%s: unexpected error: %+v", rc.name, resp.Error)
			}
		}
	})

	r.Close()
	wg.Wait()
}

func TestMCPToolAccessPolicy(t *testing.T) {
	t.Run("read mode filters and blocks write tools before validation", func(t *testing.T) {
		spy := &writeLifecycleSpyService{}
		srv, r, w, stderr := newPipeServer(spy)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); _ = srv.Serve() }()

		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "list", "method": "tools/list"})
		_, _ = r.Write(append(b, '\n'))
		line, err := readLine(w)
		if err != nil {
			t.Fatalf("read tools/list response: %v (stderr: %s)", err, stderr.String())
		}
		var listResp response
		if err := json.Unmarshal(line, &listResp); err != nil || listResp.Error != nil {
			t.Fatalf("tools/list response=%s err=%v", string(line), err)
		}
		var tls toolsListResult
		if err := json.Unmarshal(listResp.Result, &tls); err != nil {
			t.Fatal(err)
		}
		for _, tool := range tls.Tools {
			if writeToolNames[tool.Name] {
				t.Fatalf("read mode listed write tool %q", tool.Name)
			}
		}

		b, _ = json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "blocked", "method": "tools/call", "params": map[string]any{"name": "add_pr_comment", "arguments": map[string]any{}}})
		_, _ = r.Write(append(b, '\n'))
		line, err = readLine(w)
		if err != nil {
			t.Fatalf("read blocked call response: %v (stderr: %s)", err, stderr.String())
		}
		var callResp response
		if err := json.Unmarshal(line, &callResp); err != nil {
			t.Fatalf("decode blocked call response: %v", err)
		}
		if callResp.Error == nil || callResp.Error.Data == nil {
			t.Fatalf("blocked call missing error data: %#v", callResp)
		}
		if callResp.Error.Data.Code != "tool_disabled_by_policy" || callResp.Error.Data.AccessMode != "read" || callResp.Error.Code != -32000 {
			t.Fatalf("unexpected blocked call error: %#v", callResp.Error)
		}
		if len(spy.calls) != 0 {
			t.Fatalf("disabled write tool reached service: %#v", spy.calls)
		}

		_ = r.Close()
		wg.Wait()
	})

	t.Run("write mode lists write tools", func(t *testing.T) {
		srv, r, w, stderr := newPipeServerWithToolAccess(&writeLifecycleSpyService{}, ToolAccessWrite)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); _ = srv.Serve() }()

		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "list", "method": "tools/list"})
		_, _ = r.Write(append(b, '\n'))
		line, err := readLine(w)
		if err != nil {
			t.Fatalf("read tools/list response: %v (stderr: %s)", err, stderr.String())
		}
		var resp response
		if err := json.Unmarshal(line, &resp); err != nil || resp.Error != nil {
			t.Fatalf("tools/list response=%s err=%v", string(line), err)
		}
		var tls toolsListResult
		if err := json.Unmarshal(resp.Result, &tls); err != nil {
			t.Fatal(err)
		}
		listed := map[string]bool{}
		for _, tool := range tls.Tools {
			listed[tool.Name] = true
		}
		for name := range writeToolNames {
			if cap, ok := capability.LookupByMCPName(name); ok && cap.Category == capability.CategoryLocalProject {
				if listed[name] {
					t.Fatalf("local-only tool %q leaked into normal discovery", name)
				}
				continue // the separate local-catalog test asserts these are discoverable there.
			}
			if !listed[name] {
				t.Fatalf("write mode missing write tool %q", name)
			}
		}

		_ = r.Close()
		wg.Wait()
	})
}

func TestSchemasAndResults(t *testing.T) {
	store := populatedStore(t)
	svc := service.New(store)
	defer store.Close()

	srv, r, w, stderr := newPipeServer(svc)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = srv.Serve()
	}()

	send := func(req any) {
		b, _ := json.Marshal(req)
		_, _ = r.Write(append(b, '\n'))
	}
	recv := func() json.RawMessage {
		line, err := readLine(w)
		if err != nil {
			t.Fatalf("read response: %v (stderr: %s)", err, stderr.String())
		}
		return line
	}
	callResponse := func(raw json.RawMessage) (toolCallResult, error) {
		var r response
		if err := json.Unmarshal(raw, &r); err != nil {
			return toolCallResult{}, err
		}
		if r.Error != nil {
			return toolCallResult{}, fmt.Errorf("rpc error: %+v", r.Error)
		}
		var tc toolCallResult
		if err := json.Unmarshal(r.Result, &tc); err != nil {
			return toolCallResult{}, err
		}
		return tc, nil
	}

	send(map[string]any{"jsonrpc": "2.0", "method": "initialize", "id": 1})
	_ = recv()

	t.Run("search_sources defaults", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 10, "method": "tools/call",
			"params": map[string]any{"name": "search_sources", "arguments": map[string]any{"repo_id": "fixture-a", "query": "backlog"}},
		})
		tc, err := callResponse(recv())
		if err != nil {
			t.Fatal(err)
		}
		var sres service.SearchSourcesResult
		scRaw, _ := json.Marshal(tc.StructuredContent)
		json.Unmarshal(scRaw, &sres)
		if sres.RepoID != "fixture-a" {
			t.Fatalf("repo_id = %q, want fixture-a", sres.RepoID)
		}
		if sres.Limit != 20 {
			t.Fatalf("limit = %d, want 20", sres.Limit)
		}
		if sres.Offset != 0 {
			t.Fatalf("offset = %d, want 0", sres.Offset)
		}
		if sres.SearchMode != service.SearchModeFullText {
			t.Fatalf("search_mode = %q, want %q", sres.SearchMode, service.SearchModeFullText)
		}
		if sres.RequestedMode != service.SearchModeHybrid || sres.EffectiveMode != service.SearchModeFullText || sres.FallbackReason != "rag_disabled" {
			t.Fatalf("hybrid fallback contract=%#v", sres)
		}
		if len(sres.Results) == 0 || sres.Results[0].ID == "" || sres.Results[0].Path == "" {
			t.Fatalf("search results missing fields: %+v", sres)
		}
	})

	t.Run("list_sources defaults", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 11, "method": "tools/call",
			"params": map[string]any{"name": "list_sources", "arguments": map[string]any{"repo_id": "fixture-a"}},
		})
		tc, err := callResponse(recv())
		if err != nil {
			t.Fatal(err)
		}
		var lres service.ListSourcesResult
		scRaw, _ := json.Marshal(tc.StructuredContent)
		json.Unmarshal(scRaw, &lres)
		if lres.RepoID != "fixture-a" {
			t.Fatalf("repo_id = %q, want fixture-a", lres.RepoID)
		}
		if lres.Limit != 20 {
			t.Fatalf("limit = %d, want 20", lres.Limit)
		}
		if lres.Offset != 0 {
			t.Fatalf("offset = %d, want 0", lres.Offset)
		}
		if len(lres.Results) == 0 || lres.Results[0].ID == "" {
			t.Fatalf("list results empty or missing id")
		}
	})

	t.Run("get_source", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 12, "method": "tools/call",
			"params": map[string]any{"name": "get_source", "arguments": map[string]any{"repo_id": "fixture-a", "id": "DOC-123"}},
		})
		tc, err := callResponse(recv())
		if err != nil {
			t.Fatal(err)
		}
		var rec service.SourceRecord
		scRaw, _ := json.Marshal(tc.StructuredContent)
		json.Unmarshal(scRaw, &rec)
		if rec.ID != "DOC-123" || rec.Path == "" || rec.Title == "" {
			t.Fatalf("get_source missing fields: %+v", rec)
		}
	})

	t.Run("recent_changes", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 13, "method": "tools/call",
			"params": map[string]any{"name": "recent_changes", "arguments": map[string]any{"repo_id": "fixture-a", "limit": 1}},
		})
		tc, err := callResponse(recv())
		if err != nil {
			t.Fatal(err)
		}
		var recent service.RecentChangesResult
		scRaw, _ := json.Marshal(tc.StructuredContent)
		json.Unmarshal(scRaw, &recent)
		if recent.RepoID != "fixture-a" || recent.Limit != 1 || len(recent.Results) != 1 || recent.Results[0].RepoID != "fixture-a" {
			t.Fatalf("recent_changes missing scoped payload: %+v", recent)
		}
	})

	t.Run("link_check", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 22, "method": "tools/call",
			"params": map[string]any{"name": "link_check", "arguments": map[string]any{"repo_id": "fixture-a", "strict": true}},
		})
		tc, err := callResponse(recv())
		if err != nil {
			t.Fatal(err)
		}
		var link service.LinkCheckResult
		scRaw, _ := json.Marshal(tc.StructuredContent)
		json.Unmarshal(scRaw, &link)
		if link.RepoID != "fixture-a" || link.CheckedCount == 0 || link.BrokenCount != 0 || link.SuggestedAliases == nil {
			t.Fatalf("link_check missing scoped payload: %+v", link)
		}
	})

	t.Run("cache_status", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 23, "method": "tools/call",
			"params": map[string]any{"name": "cache_status", "arguments": map[string]any{"repo_id": "fixture-a"}},
		})
		tc, err := callResponse(recv())
		if err != nil {
			t.Fatal(err)
		}
		var status service.CacheStatusResult
		scRaw, _ := json.Marshal(tc.StructuredContent)
		json.Unmarshal(scRaw, &status)
		if status.RepoID != "fixture-a" || !status.WALCapable || status.JournalMode == "" || status.IndexFreshnessWarnings == 0 {
			t.Fatalf("cache_status missing fields: %+v", status)
		}
	})

	t.Run("source_backlinks", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 24, "method": "tools/call",
			"params": map[string]any{"name": "source_backlinks", "arguments": map[string]any{"repo_id": "fixture-a", "id": "DOC-123"}},
		})
		tc, err := callResponse(recv())
		if err != nil {
			t.Fatal(err)
		}
		var blres service.BacklinksResult
		scRaw, _ := json.Marshal(tc.StructuredContent)
		json.Unmarshal(scRaw, &blres)
		if blres.RepoID != "fixture-a" || blres.ID != "DOC-123" {
			t.Fatalf("backlinks scope/id mismatch: %+v", blres)
		}
	})

	t.Run("resolve_id", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 14, "method": "tools/call",
			"params": map[string]any{"name": "resolve_id", "arguments": map[string]any{"repo_id": "fixture-a", "id": "DOC-123"}},
		})
		tc, err := callResponse(recv())
		if err != nil {
			t.Fatal(err)
		}
		var res service.ResolvedID
		scRaw, _ := json.Marshal(tc.StructuredContent)
		json.Unmarshal(scRaw, &res)
		if res.ID != "DOC-123" || res.Path == "" {
			t.Fatalf("resolve_id missing fields: %+v", res)
		}
	})

	t.Run("sync_status per-record", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 15, "method": "tools/call",
			"params": map[string]any{"name": "sync_status", "arguments": map[string]any{"repo_id": "fixture-a", "id": "DOC-123"}},
		})
		tc, err := callResponse(recv())
		if err != nil {
			t.Fatal(err)
		}
		var status service.SyncStatusResult
		scRaw, _ := json.Marshal(tc.StructuredContent)
		json.Unmarshal(scRaw, &status)
		if status.SourceID != "DOC-123" {
			t.Fatalf("sync_status source_id = %v, want DOC-123", status.SourceID)
		}
	})

	t.Run("sync_status aggregate", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 16, "method": "tools/call",
			"params": map[string]any{"name": "sync_status", "arguments": map[string]any{"repo_id": "fixture-a"}},
		})
		tc, err := callResponse(recv())
		if err != nil {
			t.Fatal(err)
		}
		var agg service.SyncStatusSummaryResult
		scRaw, _ := json.Marshal(tc.StructuredContent)
		json.Unmarshal(scRaw, &agg)
		if agg.RepoID != "fixture-a" || agg.CacheEmpty {
			t.Fatalf("aggregate sync_status scope/cache mismatch: %+v", agg)
		}
	})

	t.Run("export_snapshot defaults", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 17, "method": "tools/call",
			"params": map[string]any{"name": "export_snapshot", "arguments": map[string]any{"repo_id": "fixture-a"}},
		})
		tc, err := callResponse(recv())
		if err != nil {
			t.Fatal(err)
		}
		var exp exportSnapshotSResult
		scRaw, _ := json.Marshal(tc.StructuredContent)
		json.Unmarshal(scRaw, &exp)
		if exp.RepoID != "fixture-a" || exp.Format != "json" {
			t.Fatalf("export scope/format mismatch: %+v", exp)
		}
		if exp.ContentHash == "" || exp.SnapshotID == "" {
			t.Fatalf("export identifiers missing: %+v", exp)
		}
	})

	t.Run("diff_snapshot", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 18, "method": "tools/call",
			"params": map[string]any{"name": "diff_snapshot", "arguments": map[string]any{"repo_id": "fixture-a", "base_id": "abc", "head_id": "def"}},
		})
		tc, err := callResponse(recv())
		if err != nil {
			t.Fatal(err)
		}
		var diff diffSnapshotSResult
		scRaw, _ := json.Marshal(tc.StructuredContent)
		json.Unmarshal(scRaw, &diff)
		if diff.RepoID != "fixture-a" || diff.BaseID != "abc" || diff.HeadID != "def" {
			t.Fatalf("diff scope/base/head mismatch: %+v", diff)
		}
	})

	t.Run("invalid limit returns -32602", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 19, "method": "tools/call",
			"params": map[string]any{"name": "search_sources", "arguments": map[string]any{"query": "q", "limit": "abc"}},
		})
		var r response
		json.Unmarshal(recv(), &r)
		if r.Error == nil || r.Error.Code != -32602 {
			t.Fatalf("expected -32602, got %+v", r.Error)
		}
	})

	t.Run("invalid kind returns -32602", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 20, "method": "tools/call",
			"params": map[string]any{"name": "list_sources", "arguments": map[string]any{"kind": "invalid_kind"}},
		})
		var r response
		json.Unmarshal(recv(), &r)
		if r.Error == nil || r.Error.Code != -32602 {
			t.Fatalf("expected -32602, got %+v", r.Error)
		}
	})

	t.Run("missing query returns -32602", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 21, "method": "tools/call",
			"params": map[string]any{"name": "search_sources", "arguments": map[string]any{"repo_id": "fixture-a"}},
		})
		var r response
		json.Unmarshal(recv(), &r)
		if r.Error == nil || r.Error.Code != -32602 {
			t.Fatalf("expected -32602, got %+v", r.Error)
		}
	})

	t.Run("missing repo_id returns -32602", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 25, "method": "tools/call",
			"params": map[string]any{"name": "cache_status", "arguments": map[string]any{}},
		})
		var r response
		json.Unmarshal(recv(), &r)
		if r.Error == nil || r.Error.Code != -32602 || r.Error.Data == nil || r.Error.Data.Code != "invalid_arguments" {
			t.Fatalf("expected invalid_arguments, got %+v", r.Error)
		}
	})

	t.Run("invalid snippet range returns -32602", func(t *testing.T) {
		send(map[string]any{
			"jsonrpc": "2.0", "id": 26, "method": "tools/call",
			"params": map[string]any{"name": "get_snippet", "arguments": map[string]any{"repo_id": "fixture-a", "line_start": 5, "line_end": 2}},
		})
		var r response
		json.Unmarshal(recv(), &r)
		if r.Error == nil || r.Error.Code != -32602 {
			t.Fatalf("expected -32602, got %+v", r.Error)
		}
	})

	t.Run("mutation tools are not registered", func(t *testing.T) {
		for i, name := range []string{"sync", "migrate"} {
			send(map[string]any{
				"jsonrpc": "2.0", "id": 27 + i, "method": "tools/call",
				"params": map[string]any{"name": name, "arguments": map[string]any{"repo_id": "fixture-a"}},
			})
			var r response
			json.Unmarshal(recv(), &r)
			if r.Error == nil || r.Error.Code != -32601 || r.Error.Data == nil || r.Error.Data.Code != "unknown_tool" {
				t.Fatalf("%s: expected unknown_tool, got %+v", name, r.Error)
			}
		}
	})

	r.Close()
	wg.Wait()
}

func TestMCPChunkKindSchemaIncludesGitCodeKinds(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	srv := New(io.Reader(strings.NewReader("")), io.Discard, io.Discard, service.New(store), nil)
	registry := srv.toolRegistry()
	// Source list/search accepts extensible cached kinds (including ingested
	// task/doc records); chunk search retains its existing index-kind contract.
	for _, name := range []string{"search_chunks"} {
		tool, ok := registry[name]
		if !ok {
			t.Fatalf("tool %s is not registered", name)
		}
		prop, ok := tool.definition.InputSchema.Properties["kind"]
		if !ok {
			t.Fatalf("tool %s missing kind schema", name)
		}
		if !reflect.DeepEqual(prop.Enum, []string{"issue", "issue_comment", "wiki", "pull_request", "pr_comment"}) {
			t.Fatalf("tool %s kind enum = %#v, want [issue issue_comment wiki pull_request pr_comment]", name, prop.Enum)
		}
	}
}

func TestMCPRegistryIsNameBased(t *testing.T) {
	originalDefs := append([]toolDefinition(nil), toolDefs...)
	defer func() { toolDefs = originalDefs }()
	for i, j := 0, len(toolDefs)-1; i < j; i, j = i+1, j-1 {
		toolDefs[i], toolDefs[j] = toolDefs[j], toolDefs[i]
	}
	toolDefs = append([]toolDefinition{{Name: "appended_lifecycle_probe", Description: "Probe appended lifecycle tool definition.", InputSchema: inputSchema{Type: "object", Properties: map[string]schemaProp{}}}}, toolDefs...)

	store := populatedStore(t)
	defer store.Close()
	srv := New(io.Reader(strings.NewReader("")), io.Discard, io.Discard, service.New(store), nil)
	registry := srv.toolRegistry()
	for _, name := range []string{"search_sources", "get_source", "list_sources", "resolve_id", "repo_status", "sync_live", "index_repo", "doctor"} {
		tool, ok := registry[name]
		if !ok {
			t.Fatalf("tool %s is not registered", name)
		}
		if tool.definition.Name != name {
			t.Fatalf("registry[%q].definition.Name = %q", name, tool.definition.Name)
		}
	}

	var out bytes.Buffer
	srv.writer = &out
	srv.toolsList(context.Background(), request{JSONRPC: "2.0"})
	var resp response
	if err := json.Unmarshal(bytesTrimSpace(out.Bytes()), &resp); err != nil {
		t.Fatal(err)
	}
	var tls toolsListResult
	if err := json.Unmarshal(resp.Result, &tls); err != nil {
		t.Fatal(err)
	}
	expectedNames := expectedToolNamesForAccess(ToolAccessRead)
	if len(tls.Tools) != len(expectedNames) {
		t.Fatalf("tools count = %d, want %d", len(tls.Tools), len(expectedNames))
	}
	for i, want := range expectedNames {
		if tls.Tools[i].Name != want {
			t.Fatalf("tool[%d].Name = %q, want %q", i, tls.Tools[i].Name, want)
		}
	}
}

func TestMCPWriteCapabilitiesComeFromRegistry(t *testing.T) {
	spy := &writeLifecycleSpyService{}
	srv := NewWithToolAccess(io.Reader(strings.NewReader("")), io.Discard, io.Discard, spy, nil, ToolAccessWrite)
	registry := srv.toolRegistry()
	for _, cap := range capability.MCPWriteCapabilities() {
		if _, ok := registry[cap.MCPName]; !ok {
			t.Fatalf("MCP registry missing enabled write capability %s (%s)", cap.ID, cap.MCPName)
		}
		if cap.Safety != capability.SafetyReadOnly && !writeToolNames[cap.MCPName] {
			t.Fatalf("writeToolNames missing enabled write capability %s (%s)", cap.ID, cap.MCPName)
		}
	}
	if isUnsupportedCapabilityTool("create_issue") || isUnsupportedCapabilityTool("create-issue") {
		t.Fatal("create_issue should be a registered MCP write capability, not unsupported")
	}
	for _, cap := range capability.WriteCapabilities() {
		if cap.MCP.Enabled || cap.MCPName == "" {
			continue
		}
		if !isUnsupportedCapabilityTool(cap.MCPName) {
			t.Fatalf("MCP-disabled capability %s (%s) should be unsupported", cap.ID, cap.MCPName)
		}
	}
}

func TestMCPReadModeClassifiesEveryEnabledMutationBySafety(t *testing.T) {
	for _, cap := range capability.Capabilities() {
		if !cap.MCP.Enabled || cap.MCPName == "" || cap.Safety == capability.SafetyReadOnly {
			continue
		}
		if !writeToolNames[cap.MCPName] {
			t.Fatalf("read-mode mutation filter missing %s (%s, safety=%s)", cap.ID, cap.MCPName, cap.Safety)
		}
	}
	if !writeToolNames["repository_docs_index"] {
		t.Fatal("repository_docs_index must be hidden and blocked in read-only MCP mode")
	}
}

func TestMCPRAGCapabilitiesComeFromRegistry(t *testing.T) {
	spy := &writeLifecycleSpyService{}
	srv := NewWithToolAccess(io.Reader(strings.NewReader("")), io.Discard, io.Discard, spy, nil, ToolAccessWrite)
	registry := srv.toolRegistry()
	for _, cap := range capability.MCPRAGCapabilities() {
		tool, ok := registry[cap.MCPName]
		if !ok {
			t.Fatalf("MCP registry missing enabled RAG capability %s (%s)", cap.ID, cap.MCPName)
		}
		if tool.definition.Description == "" || tool.definition.InputSchema.Type != "object" {
			t.Fatalf("MCP RAG capability %s has incomplete tool definition: %#v", cap.ID, tool.definition)
		}
	}
	for _, cap := range capability.RAGCapabilities() {
		if cap.MCP.Enabled || cap.MCPName == "" {
			continue
		}
		if !isUnsupportedCapabilityTool(cap.MCPName) {
			t.Fatalf("MCP-disabled RAG capability %s (%s) should be unsupported", cap.ID, cap.MCPName)
		}
		if _, ok := registry[cap.MCPName]; ok {
			t.Fatalf("MCP-disabled RAG capability %s (%s) should not be registered", cap.ID, cap.MCPName)
		}
	}
}

func TestMCPLifecycleTools(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	ctx := context.Background()
	if err := store.AddRepository(ctx, cache.RepositoryBinding{RepoID: "empty-repo", Owner: "owner", Name: "empty", APIBaseURL: "https://example.invalid/api", Scopes: []cache.RepositoryScope{cache.RepositoryScopeIssues}}); err != nil {
		t.Fatal(err)
	}
	srv, r, w, stderr := newPipeServerWithToolAccess(service.New(store), ToolAccessWrite)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = srv.Serve()
	}()
	call := func(name string, args map[string]any) toolCallResult {
		t.Helper()
		req := map[string]any{"jsonrpc": "2.0", "id": name, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}}
		b, _ := json.Marshal(req)
		_, _ = r.Write(append(b, '\n'))
		line, err := readLine(w)
		if err != nil {
			t.Fatalf("read %s response: %v (stderr: %s)", name, err, stderr.String())
		}
		return decodeToolCallResult(t, line)
	}

	listed := map[string]bool{}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "tools", "method": "tools/list"})
	_, _ = r.Write(append(b, '\n'))
	line, err := readLine(w)
	if err != nil {
		t.Fatalf("read tools/list response: %v", err)
	}
	var resp response
	if err := json.Unmarshal(line, &resp); err != nil || resp.Error != nil {
		t.Fatalf("tools/list response=%s err=%v", string(line), err)
	}
	var tls toolsListResult
	if err := json.Unmarshal(resp.Result, &tls); err != nil {
		t.Fatal(err)
	}
	for _, tool := range tls.Tools {
		listed[tool.Name] = true
	}
	for _, name := range []string{"repo_status", "sync_live", "create_issue", "add_issue_comment", "update_issue_comment", "update_issue", "create_pr", "update_pr", "add_pr_comment", "add_pr_review_comment", "reply_pr_review_comment", "link_pr_issue", "create_page", "update_page", "delete_page", "add_label", "index_repo", "auth_status", "doctor"} {
		if !listed[name] {
			t.Fatalf("tools/list missing lifecycle tool %q", name)
		}
	}
	for _, name := range []string{"add_comment", "create-page", "update-page"} {
		if listed[name] {
			t.Fatalf("tools/list advertised write tool %q", name)
		}
	}

	statusCall := call("repo_status", map[string]any{})
	var status repoStatusResult
	decodeStructured(t, statusCall, &status)
	if status.BindingState != "selection_required" || !reflect.DeepEqual(status.AvailableBindings, []string{"empty-repo", "fixture-a"}) {
		t.Fatalf("repo_status discovery = %+v", status)
	}

	syncCall := call("sync_live", map[string]any{"repo_id": "fixture-a", "issues": true, "remote_alias": "issue:42", "idempotency_key": "mcp-lifecycle-sync-issue-42"})
	var syncResult syncLiveResult
	decodeStructured(t, syncCall, &syncResult)
	if syncResult.FreshCount != 0 || len(syncResult.Results) != 0 || !containsString(syncResult.Collections, "issues") || !containsLifecycleDiagnostic(syncResult.Diagnostics, "mcp_live_not_configured") {
		t.Fatalf("sync_live result=%+v", syncResult)
	}

	bulkSyncCall := call("sync_live", map[string]any{"repo_id": "fixture-a", "issues": true, "idempotency_key": "mcp-lifecycle-bulk-issues"})
	var bulkSyncResult syncLiveResult
	decodeStructured(t, bulkSyncCall, &bulkSyncResult)
	if bulkSyncResult.SuccessCount != 0 || bulkSyncResult.FailureCount != 0 || !containsString(bulkSyncResult.Collections, "issues") || !containsLifecycleDiagnostic(bulkSyncResult.Diagnostics, "mcp_live_not_configured") {
		t.Fatalf("bulk sync_live result=%+v", bulkSyncResult)
	}

	indexCall := call("index_repo", map[string]any{"repo_id": "fixture-a"})
	var indexResult service.OperationResult
	decodeStructured(t, indexCall, &indexResult)
	if indexResult.Command != "index" || indexResult.Status != "ok" {
		t.Fatalf("index_repo result=%+v", indexResult)
	}

	authCall := call("auth_status", map[string]any{})
	var authResult authStatusResult
	decodeStructured(t, authCall, &authResult)
	if strings.Contains(fmt.Sprint(authResult), "test-token") {
		t.Fatalf("auth_status leaked token: %+v", authResult)
	}

	doctorCall := call("doctor", map[string]any{})
	var doctor doctorResult
	decodeStructured(t, doctorCall, &doctor)
	if doctor.Status != "ok" || doctor.Diagnostics == nil {
		t.Fatalf("doctor result=%+v", doctor)
	}
	if doctor.ToolAccess != "write" {
		t.Fatalf("doctor tool_access=%q, want write", doctor.ToolAccess)
	}
	doctorRepoCall := call("doctor", map[string]any{"repo_id": "fixture-a"})
	var doctorRepo doctorResult
	decodeStructured(t, doctorRepoCall, &doctorRepo)
	if doctorRepo.Repo == nil || doctorRepo.Cache == nil || doctorRepo.Sync == nil || doctorRepo.Index == nil || doctorRepo.Auth == nil {
		t.Fatalf("repo doctor missing sections: %+v", doctorRepo)
	}

	listedSources := call("list_sources", map[string]any{"repo_id": "fixture-a", "kind": "issue"})
	var sources service.ListSourcesResult
	decodeStructured(t, listedSources, &sources)
	if len(sources.Results) == 0 {
		t.Fatalf("list_sources after sync returned no records")
	}
	searchedSources := call("search_sources", map[string]any{"repo_id": "fixture-a", "query": "issue", "kind": "issue"})
	var searched service.SearchSourcesResult
	decodeStructured(t, searchedSources, &searched)
	if len(searched.Results) == 0 {
		t.Fatalf("search_sources after sync returned no records")
	}
	_ = r.Close()
	wg.Wait()
}

func TestMCPAuthStatusUsesCredentialResolverMockKeychain(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	resolver := auth.NewCredentialResolverWithProvider(config.StaticCredentialProvider{Source: "mock-keychain", Token: "secret-token", StoreMode: "keychain"})
	var buf bytes.Buffer
	srv := New(strings.NewReader(""), &buf, io.Discard, service.New(store), resolver)
	id := json.RawMessage(`"auth"`)
	srv.callAuthStatus(context.Background(), &id, json.RawMessage(`{}`))

	var resp response
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &resp); err != nil {
		t.Fatalf("unmarshal response: %v body=%q", err, buf.String())
	}
	if resp.Error != nil {
		t.Fatalf("auth_status returned error: %+v", resp.Error)
	}
	var callResult toolCallResult
	if err := json.Unmarshal(resp.Result, &callResult); err != nil {
		t.Fatalf("unmarshal call result: %v", err)
	}
	var status authStatusResult
	decodeStructured(t, callResult, &status)
	if !status.Present || status.Source != "mock-keychain" || status.StoreMode != "keychain" {
		t.Fatalf("auth_status=%+v", status)
	}
	if strings.Contains(fmt.Sprint(callResult), "secret-token") {
		t.Fatalf("auth_status leaked token: %+v", callResult)
	}
}

func TestMCPAuthStatusJSONRPCHandlerPreservesCredentialResolver(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	resolver := auth.NewCredentialResolverWithProvider(config.StaticCredentialProvider{Source: "mock-keychain", Token: "secret-token", StoreMode: "keychain"})
	handler := NewRPCHandlerWithCredentialResolver(service.New(store), resolver)
	params := json.RawMessage(`{"name":"auth_status","arguments":{}}`)
	id := json.RawMessage(`"auth"`)
	resp, ok := handler.Handle(context.Background(), request{JSONRPC: "2.0", ID: &id, Method: "tools/call", Params: &params})
	if !ok || resp == nil {
		t.Fatal("auth_status JSON-RPC returned no response")
	}
	if resp.Error != nil {
		t.Fatalf("auth_status returned error: %+v", resp.Error)
	}
	var callResult toolCallResult
	if err := json.Unmarshal(resp.Result, &callResult); err != nil {
		t.Fatalf("unmarshal call result: %v", err)
	}
	var status authStatusResult
	decodeStructured(t, callResult, &status)
	if !status.Present || status.Source != "mock-keychain" || status.StoreMode != "keychain" {
		t.Fatalf("auth_status=%+v", status)
	}
	if strings.Contains(fmt.Sprint(callResult), "secret-token") {
		t.Fatalf("auth_status leaked token: %+v", callResult)
	}
}

type indexRepoSpyService struct {
	serviceInterface
	indexCalls      []service.OperationRequest
	staleIndexCalls []service.StaleIndexRequest
}

func (s *indexRepoSpyService) Index(ctx context.Context, req service.OperationRequest) (service.OperationResult, error) {
	s.indexCalls = append(s.indexCalls, req)
	return service.OperationResult{Command: "index", Status: "ok", ProcessedCount: 3, Evidence: "snapshot_id=spy-snapshot", GeneratedAt: time.Date(2026, 6, 26, 10, 0, 0, 0, time.UTC)}, nil
}

func (s *indexRepoSpyService) StaleIndex(ctx context.Context, req service.StaleIndexRequest) (service.StaleIndexResult, error) {
	s.staleIndexCalls = append(s.staleIndexCalls, req)
	return service.StaleIndexResult{RepoID: req.RepoID}, nil
}

func TestMCPIndexRepoDelegatesServiceIndex(t *testing.T) {
	spy := &indexRepoSpyService{}
	srv, r, w, stderr := newPipeServerWithToolAccess(spy, ToolAccessWrite)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = srv.Serve() }()

	call := func(name string, args map[string]any) toolCallResult {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": name, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		_, _ = r.Write(append(b, '\n'))
		line, err := readLine(w)
		if err != nil {
			t.Fatalf("read %s response: %v (stderr: %s)", name, err, stderr.String())
		}
		return decodeToolCallResult(t, line)
	}

	indexResult := call("index_repo", map[string]any{"repo_id": "fixture-a"})
	var opResult service.OperationResult
	decodeStructured(t, indexResult, &opResult)

	if len(spy.indexCalls) != 1 {
		t.Fatalf("SCN-MCP-INDEX-REPO-DELEGATES-SERVICE-INDEX: Index call count = %d, want 1", len(spy.indexCalls))
	}
	if len(spy.staleIndexCalls) != 0 {
		t.Fatalf("SCN-MCP-INDEX-REPO-DELEGATES-SERVICE-INDEX: StaleIndex call count = %d, want 0", len(spy.staleIndexCalls))
	}
	if opResult.Command != "index" {
		t.Fatalf("SCN-MCP-INDEX-REPO-DELEGATES-SERVICE-INDEX: Command = %q, want index", opResult.Command)
	}
	if opResult.Status != "ok" {
		t.Fatalf("SCN-MCP-INDEX-REPO-DELEGATES-SERVICE-INDEX: Status = %q, want ok", opResult.Status)
	}
	if opResult.ProcessedCount != 3 {
		t.Fatalf("SCN-MCP-INDEX-REPO-DELEGATES-SERVICE-INDEX: ProcessedCount = %d, want 3", opResult.ProcessedCount)
	}

	_ = r.Close()
	wg.Wait()
}

type writeLifecycleSpyService struct {
	serviceInterface
	calls map[string]service.WriteCommandRequest
}

func TestPRReviewCommentSchemaMakesLineTheOrdinaryCoordinate(t *testing.T) {
	schema := writeToolInputSchema("add_pr_review_comment")
	if !containsString(schema.Required, "line") {
		t.Fatalf("required=%v, want line", schema.Required)
	}
	if !strings.Contains(schema.Properties["line"].Description, "current-side file line") {
		t.Fatalf("line description=%q", schema.Properties["line"].Description)
	}
	if !strings.Contains(schema.Properties["position"].Description, "not a diff-hunk offset") {
		t.Fatalf("position description=%q", schema.Properties["position"].Description)
	}
}

func (s *writeLifecycleSpyService) record(command string, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	if s.calls == nil {
		s.calls = map[string]service.WriteCommandRequest{}
	}
	s.calls[command] = req
	return service.WriteCommandResult{Command: command, Status: "succeeded", RepoID: req.RepoID, ID: "PR-7", RemoteID: "7", RemoteNumber: req.Number, IdempotencyKey: req.IdempotencyKey, GeneratedAt: time.Date(2026, 6, 27, 12, 0, 0, 0, time.UTC)}, nil
}

func (s *writeLifecycleSpyService) CreateIssue(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.record("create-issue", req)
}

func (s *writeLifecycleSpyService) AddComment(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.record("add-comment", req)
}

func (s *writeLifecycleSpyService) UpdateComment(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.record("update-comment", req)
}

func (s *writeLifecycleSpyService) UpdateIssue(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.record("update-issue", req)
}

func (s *writeLifecycleSpyService) CreatePR(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.record("create-pr", req)
}

func (s *writeLifecycleSpyService) UpdatePR(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.record("update-pr", req)
}

func (s *writeLifecycleSpyService) AddPRComment(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.record("add-pr-comment", req)
}

func (s *writeLifecycleSpyService) AddPRReviewComment(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.record("add-pr-review-comment", req)
}

func (s *writeLifecycleSpyService) ReplyPRReviewComment(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.record("reply-pr-review-comment", req)
}

func (s *writeLifecycleSpyService) LinkPRIssue(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.record("link-pr-issue", req)
}

func (s *writeLifecycleSpyService) CreatePage(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.record("create-page", req)
}

func (s *writeLifecycleSpyService) UpdatePage(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.record("update-page", req)
}

func (s *writeLifecycleSpyService) DeletePage(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.record("delete-page", req)
}

func (s *writeLifecycleSpyService) AddLabel(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.record("add-label", req)
}

func TestMCPWriteLifecycleToolsDelegateToService(t *testing.T) {
	spy := &writeLifecycleSpyService{}
	srv, r, w, stderr := newPipeServerWithToolAccess(spy, ToolAccessWrite)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = srv.Serve() }()

	call := func(name string, args map[string]any) service.WriteCommandResult {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": name, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		_, _ = r.Write(append(b, '\n'))
		line, err := readLine(w)
		if err != nil {
			t.Fatalf("read %s response: %v (stderr: %s)", name, err, stderr.String())
		}
		result := decodeToolCallResult(t, line)
		var write service.WriteCommandResult
		decodeStructured(t, result, &write)
		return write
	}

	call("create_issue", map[string]any{"repo_id": "fixture-a", "write_mode": "live", "title": "new issue", "body": "issue body", "labels": []string{"bug"}, "milestone": "MILESTONE-1", "idempotency_key": "issue-create-key"})
	call("add_issue_comment", map[string]any{"repo_id": "fixture-a", "write_mode": "live", "issue_id": "ISSUE-16", "body": "proposal", "idempotency_key": "issue-comment-key"})
	call("update_issue_comment", map[string]any{"repo_id": "fixture-a", "write_mode": "live", "comment_id": "c16", "number": 16, "body": "updated\ncomment", "idempotency_key": "issue-comment-update-key"})
	call("update_issue", map[string]any{"repo_id": "fixture-a", "write_mode": "live", "number": 16, "title": "updated", "state": "closed", "labels": []string{"enhancement"}, "clear_milestone": true, "idempotency_key": "issue-update-key"})
	call("create_pr", map[string]any{"repo_id": "fixture-a", "write_mode": "live", "title": "PR", "body": "body", "head": "topic", "base": "main", "idempotency_key": "create-pr-key"})
	call("update_pr", map[string]any{"repo_id": "fixture-a", "write_mode": "live", "number": 7, "body": "new body", "idempotency_key": "update-pr-key"})
	call("add_pr_comment", map[string]any{"repo_id": "fixture-a", "write_mode": "live", "number": 7, "body": "tested", "idempotency_key": "pr-comment-key"})
	call("add_pr_review_comment", map[string]any{"repo_id": "fixture-a", "write_mode": "live", "number": 7, "path": "internal/service/service.go", "line": 42, "position": 42, "body": "inline", "idempotency_key": "pr-review-comment-key"})
	call("reply_pr_review_comment", map[string]any{"repo_id": "fixture-a", "write_mode": "live", "number": 7, "discussion_id": "D7", "parent_comment_id": "302", "body": "confirmed", "idempotency_key": "pr-review-reply-key"})
	call("link_pr_issue", map[string]any{"repo_id": "fixture-a", "write_mode": "live", "pr_number": 7, "issue_id": "issue:16", "strategy": "auto", "idempotency_key": "link-key"})
	call("create_page", map[string]any{"repo_id": "fixture-a", "write_mode": "live", "slug": "docs/parity", "title": "Parity", "body": "wiki body", "idempotency_key": "create-page-key"})
	call("update_page", map[string]any{"repo_id": "fixture-a", "write_mode": "live", "id": "docs/parity", "path": "docs/parity.md", "sha": "sha-1", "title": "Parity updated", "body": "updated body", "idempotency_key": "update-page-key"})
	call("delete_page", map[string]any{"repo_id": "fixture-a", "write_mode": "live", "slug": "docs/parity", "sha": "sha-1", "idempotency_key": "delete-page-key"})
	call("add_label", map[string]any{"repo_id": "fixture-a", "write_mode": "live", "number": 16, "label": "triaged", "idempotency_key": "add-label-key"})

	assertReq := func(command string) service.WriteCommandRequest {
		t.Helper()
		req, ok := spy.calls[command]
		if !ok {
			t.Fatalf("missing service call %s in %#v", command, spy.calls)
		}
		if req.RepoID != "fixture-a" || req.Mode != service.WriteModeLive || req.IdempotencyKey == "" {
			t.Fatalf("%s request=%#v", command, req)
		}
		return req
	}
	if req := assertReq("create-issue"); req.Title != "new issue" || req.Body != "issue body" || len(req.Labels) != 1 || req.Labels[0] != "bug" || req.Milestone != "MILESTONE-1" {
		t.Fatalf("create-issue req=%#v", req)
	}
	if req := assertReq("add-comment"); req.IssueID != "ISSUE-16" || req.Body != "proposal" {
		t.Fatalf("add-comment req=%#v", req)
	}
	if req := assertReq("update-comment"); req.Number != 16 || req.CommentID != "c16" || req.Body != "updated\ncomment" {
		t.Fatalf("update-comment req=%#v", req)
	}
	if req := assertReq("update-issue"); req.Number != 16 || req.Title != "updated" || req.State != "closed" || len(req.Labels) != 1 || req.Labels[0] != "enhancement" || !req.ClearMilestone {
		t.Fatalf("update-issue req=%#v", req)
	}
	if req := assertReq("create-pr"); req.Title != "PR" || req.Head != "topic" || req.Base != "main" {
		t.Fatalf("create-pr req=%#v", req)
	}
	if req := assertReq("update-pr"); req.Number != 7 || req.Body != "new body" {
		t.Fatalf("update-pr req=%#v", req)
	}
	if req := assertReq("add-pr-comment"); req.Number != 7 || req.Body != "tested" {
		t.Fatalf("add-pr-comment req=%#v", req)
	}
	if req := assertReq("add-pr-review-comment"); req.Number != 7 || req.Body != "inline" || req.Path != "internal/service/service.go" || req.Line != 42 || req.Position != 42 {
		t.Fatalf("add-pr-review-comment req=%#v", req)
	}
	if req := assertReq("reply-pr-review-comment"); req.Number != 7 || req.DiscussionID != "D7" || req.ParentID != "302" || req.Body != "confirmed" {
		t.Fatalf("reply-pr-review-comment req=%#v", req)
	}
	if req := assertReq("link-pr-issue"); req.Number != 7 || req.IssueID != "issue:16" || req.Strategy != "auto" {
		t.Fatalf("link-pr-issue req=%#v", req)
	}
	if req := assertReq("create-page"); req.Slug != "docs/parity" || req.Title != "Parity" || req.Body != "wiki body" {
		t.Fatalf("create-page req=%#v", req)
	}
	if req := assertReq("update-page"); req.ID != "docs/parity" || req.Path != "docs/parity.md" || req.Sha != "sha-1" || req.Title != "Parity updated" || req.Body != "updated body" {
		t.Fatalf("update-page req=%#v", req)
	}
	if req := assertReq("delete-page"); req.Slug != "docs/parity" || req.Sha != "sha-1" {
		t.Fatalf("delete-page req=%#v", req)
	}
	if req := assertReq("add-label"); req.Number != 16 || req.Label != "triaged" {
		t.Fatalf("add-label req=%#v", req)
	}

	_ = r.Close()
	wg.Wait()
}

type prDiscussionsSpyService struct {
	serviceInterface
	req service.PRDiscussionRequest
}

func (s *prDiscussionsSpyService) ListPRDiscussions(_ context.Context, req service.PRDiscussionRequest) (service.PRDiscussionsResult, error) {
	s.req = req
	resolved := false
	return service.PRDiscussionsResult{RepoID: req.RepoID, Number: req.Number, UnresolvedOnly: req.UnresolvedOnly, Discussions: []service.PRDiscussion{{ID: "D7", Kind: "inline", Resolved: &resolved, Comments: []service.PRReviewComment{{ID: "301", Body: "review", Author: "alice"}}}}, GeneratedAt: time.Date(2026, 6, 28, 12, 0, 0, 0, time.UTC)}, nil
}

func TestMCPListPRDiscussionsDelegatesToService(t *testing.T) {
	spy := &prDiscussionsSpyService{}
	srv, r, w, stderr := newPipeServerWithToolAccess(spy, ToolAccessRead)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = srv.Serve() }()

	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "pr-discussions", "method": "tools/call", "params": map[string]any{"name": "list_pr_discussions", "arguments": map[string]any{"repo_id": "fixture-a", "number": 7, "unresolved_only": true}}})
	_, _ = r.Write(append(b, '\n'))
	line, err := readLine(w)
	if err != nil {
		t.Fatalf("read response: %v (stderr: %s)", err, stderr.String())
	}
	result := decodeToolCallResult(t, line)
	var discussions service.PRDiscussionsResult
	decodeStructured(t, result, &discussions)
	if spy.req.RepoID != "fixture-a" || spy.req.Number != 7 || !spy.req.UnresolvedOnly {
		t.Fatalf("request=%+v", spy.req)
	}
	if len(discussions.Discussions) != 1 || discussions.Discussions[0].ID != "D7" || discussions.Discussions[0].Comments[0].Author != "alice" {
		t.Fatalf("discussions=%+v", discussions)
	}

	_ = r.Close()
	wg.Wait()
}

type syncLiveBoundsSpyService struct {
	serviceInterface
	bulkIssuesCalls        []service.BulkSyncRequest
	bulkIssueCommentsCalls []service.BulkSyncRequest
	bulkWikiCalls          []service.BulkSyncRequest
	bulkPullsCalls         []service.BulkSyncRequest
	bulkPRCommentsCalls    []service.BulkSyncRequest
	syncRequests           []service.SyncRequest
}

func (s *syncLiveBoundsSpyService) ProviderMode() gitcode.ProviderMode {
	return gitcode.ProviderModeLive
}

func (s *syncLiveBoundsSpyService) ResolveSyncSelection(_ context.Context, _ string, selected service.SyncSelection) (service.SyncSelection, error) {
	return service.SelectSyncCollections([]service.RepositoryScope{service.RepositoryScopeIssues, service.RepositoryScopeWiki}, selected)
}

func (s *syncLiveBoundsSpyService) BulkSyncAll(ctx context.Context, req service.BulkSyncRequest) (*service.SyncResourcesResult, error) {
	a, aErr := s.BulkSyncIssues(ctx, req)
	b, bErr := s.BulkSyncWiki(ctx, req)
	out := &service.SyncResourcesResult{Results: append(a.Results, b.Results...), Failures: append(a.Failures, b.Failures...)}
	out.SuccessCount, out.FailureCount = len(out.Results), len(out.Failures)
	service.MergeSyncTraversal(out, a, aErr)
	service.MergeSyncTraversal(out, b, bErr)
	if aErr != nil {
		return out, aErr
	}
	return out, bErr
}

func (s *syncLiveBoundsSpyService) BulkSyncIssues(ctx context.Context, req service.BulkSyncRequest) (*service.SyncResourcesResult, error) {
	s.bulkIssuesCalls = append(s.bulkIssuesCalls, req)
	if req.IdempotencyKey == "recoverable-prefix" {
		failure := service.ResourceError{SourceID: "issue:*", RemoteType: "issues", FailureClass: "partial_response", ResponseBytes: 512, DecodeOffset: 511, Attempts: 2, Message: "truncated JSON"}
		result := &service.SyncResourcesResult{
			Results:      []service.SyncResult{{Status: "succeeded", Freshness: service.FreshnessFresh, Record: service.SourceSummary{ID: "ISSUE-1"}}},
			Failures:     []service.ResourceError{failure},
			SuccessCount: 1,
			FailureCount: 1,
		}
		return result, &service.PartialSyncError{Errors: result.Failures, SuccessCount: 1, FailureCount: 1}
	}
	result := &service.SyncResourcesResult{
		Results:      []service.SyncResult{},
		Failures:     []service.ResourceError{},
		SuccessCount: 0,
		FailureCount: 0,
	}
	return result, &service.PartialSyncError{Diagnostic: service.SyncDiagnosticTimeout, TotalRequested: 7}
}

func (s *syncLiveBoundsSpyService) BulkSyncIssueComments(ctx context.Context, req service.BulkSyncRequest) (*service.SyncResourcesResult, error) {
	s.bulkIssueCommentsCalls = append(s.bulkIssueCommentsCalls, req)
	return &service.SyncResourcesResult{Results: []service.SyncResult{{Status: "succeeded"}}, SuccessCount: 1}, nil
}

func (s *syncLiveBoundsSpyService) BulkSyncWiki(ctx context.Context, req service.BulkSyncRequest) (*service.SyncResourcesResult, error) {
	s.bulkWikiCalls = append(s.bulkWikiCalls, req)
	return &service.SyncResourcesResult{Results: []service.SyncResult{{Status: "succeeded"}}, SuccessCount: 1}, nil
}

func (s *syncLiveBoundsSpyService) BulkSyncPullRequests(ctx context.Context, req service.BulkSyncRequest) (*service.SyncResourcesResult, error) {
	s.bulkPullsCalls = append(s.bulkPullsCalls, req)
	return &service.SyncResourcesResult{Results: []service.SyncResult{{Status: "succeeded"}}, SuccessCount: 1}, nil
}

func (s *syncLiveBoundsSpyService) BulkSyncPRComments(ctx context.Context, req service.BulkSyncRequest) (*service.SyncResourcesResult, error) {
	s.bulkPRCommentsCalls = append(s.bulkPRCommentsCalls, req)
	if req.RemoteAlias == "pr:9" {
		failure := service.ResourceError{SourceID: "9:failed", RemoteType: "pr_comment", FailureClass: "provider_error", Endpoint: "pulls/9/comments", StatusCode: 502, RecoveryAction: "retry", Message: "provider failed"}
		result := &service.SyncResourcesResult{
			Results:      []service.SyncResult{{Status: "succeeded", Record: service.SourceSummary{ID: "PRCOMMENT-9-ok"}}},
			Failures:     []service.ResourceError{failure},
			SuccessCount: 1,
			FailureCount: 1,
		}
		return result, &service.PartialSyncError{Errors: result.Failures, SuccessCount: 1, FailureCount: 1, Diagnostic: service.SyncDiagnosticTimeout}
	}
	return &service.SyncResourcesResult{Results: []service.SyncResult{{Status: "succeeded"}}, SuccessCount: 1}, nil
}

func (s *syncLiveBoundsSpyService) SyncToCache(ctx context.Context, req service.SyncRequest) (service.SyncResult, error) {
	s.syncRequests = append(s.syncRequests, req)
	return service.SyncResult{Status: "succeeded"}, nil
}

func TestMCPSyncLivePropagatesBoundsAndDiagnostics(t *testing.T) {
	spy := &syncLiveBoundsSpyService{}
	srv, r, w, stderr := newPipeServerWithToolAccess(spy, ToolAccessWrite)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = srv.Serve() }()

	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      "sync-live-bounds",
		"method":  "tools/call",
		"params": map[string]any{
			"name": "sync_live",
			"arguments": map[string]any{
				"repo_id":     "fixture-a",
				"issues":      true,
				"max_pages":   2,
				"max_records": 7,
				"per_page":    3,
			},
		},
	})
	_, _ = r.Write(append(b, '\n'))
	line, err := readLine(w)
	if err != nil {
		t.Fatalf("read sync_live response: %v (stderr: %s)", err, stderr.String())
	}
	callResult := decodeToolCallResult(t, line)
	var result syncLiveResult
	decodeStructured(t, callResult, &result)

	if len(spy.bulkIssuesCalls) != 1 {
		t.Fatalf("BulkSyncIssues calls = %d, want 1", len(spy.bulkIssuesCalls))
	}
	req := spy.bulkIssuesCalls[0]
	if req.PerPage != 3 {
		t.Fatalf("PerPage = %d, want 3", req.PerPage)
	}
	if req.Bounds == nil || req.Bounds.MaxPages != 2 || req.Bounds.MaxRecords != 7 {
		t.Fatalf("Bounds = %+v, want max_pages=2 max_records=7", req.Bounds)
	}
	if !containsLifecycleDiagnostic(result.Diagnostics, string(service.SyncDiagnosticTimeout)) {
		t.Fatalf("diagnostics = %+v, want sync_timeout", result.Diagnostics)
	}

	b, _ = json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      "sync-live-recoverable-prefix",
		"method":  "tools/call",
		"params": map[string]any{
			"name": "sync_live",
			"arguments": map[string]any{
				"repo_id":         "fixture-a",
				"issues":          true,
				"idempotency_key": "recoverable-prefix",
			},
		},
	})
	_, _ = r.Write(append(b, '\n'))
	line, err = readLine(w)
	if err != nil {
		t.Fatalf("read partial prefix response: %v (stderr: %s)", err, stderr.String())
	}
	callResult = decodeToolCallResult(t, line)
	decodeStructured(t, callResult, &result)
	if result.SuccessCount != 1 || result.FailureCount != 1 || len(result.Results) != 1 || len(result.Failures) != 1 || result.Results[0].Record.ID != "ISSUE-1" {
		t.Fatalf("recoverable prefix result=%+v", result)
	}
	if result.Failures[0].FailureClass != "partial_response" || result.Failures[0].ResponseBytes != 512 || result.Failures[0].DecodeOffset != 511 || result.Failures[0].Attempts != 2 {
		t.Fatalf("recoverable prefix failure=%+v", result.Failures[0])
	}
	if !containsLifecycleDiagnostic(result.Diagnostics, "partial_sync") {
		t.Fatalf("recoverable prefix diagnostics=%+v", result.Diagnostics)
	}

	_ = r.Close()
	wg.Wait()
}

func TestMCPSyncLiveCommentSurfaceRouting(t *testing.T) {
	spy := &syncLiveBoundsSpyService{}
	srv, r, w, stderr := newPipeServerWithToolAccess(spy, ToolAccessWrite)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = srv.Serve() }()

	call := func(id, name string, args map[string]any) response {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		_, _ = r.Write(append(b, '\n'))
		line, err := readLine(w)
		if err != nil {
			t.Fatalf("read %s response: %v (stderr: %s)", name, err, stderr.String())
		}
		var resp response
		if err := json.Unmarshal(line, &resp); err != nil {
			t.Fatalf("decode %s response: %v\n%s", name, err, string(line))
		}
		return resp
	}
	structured := func(resp response) syncLiveResult {
		t.Helper()
		var result toolCallResult
		if err := json.Unmarshal(resp.Result, &result); err != nil {
			t.Fatalf("decode tool result: %v", err)
		}
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatalf("encode structured content: %v", err)
		}
		var out syncLiveResult
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode structured content: %v", err)
		}
		return out
	}

	targetResp := call("targeted-issue", "sync_live", map[string]any{"repo_id": "fixture-a", "issues": true, "remote_alias": "issue:42"})
	if targetResp.Error != nil {
		t.Fatalf("targeted issue response error=%+v", targetResp.Error)
	}
	if len(spy.syncRequests) != 1 || spy.syncRequests[0].RemoteAlias != "issue:42" || len(spy.bulkIssuesCalls) != 0 {
		t.Fatalf("targeted issue routing syncRequests=%+v issueCalls=%+v", spy.syncRequests, spy.bulkIssuesCalls)
	}

	boundedTargetResp := call("bounded-targeted-issue", "sync_live", map[string]any{"repo_id": "fixture-a", "issues": true, "remote_alias": "issue:42", "max_pages": 1})
	if boundedTargetResp.Error == nil || !strings.Contains(boundedTargetResp.Error.Data.Message, "apply to collection sync only") {
		t.Fatalf("bounded targeted response=%+v", boundedTargetResp.Error)
	}
	if len(spy.syncRequests) != 1 || len(spy.bulkIssuesCalls) != 0 {
		t.Fatalf("bounded target called service: sync=%+v issues=%+v", spy.syncRequests, spy.bulkIssuesCalls)
	}

	issueResp := call("issue-comments", "sync_live", map[string]any{"repo_id": "fixture-a", "comments": true, "remote_alias": "issue:42"})
	if issueResp.Error != nil {
		t.Fatalf("issue comments response error=%+v", issueResp.Error)
	}
	if len(spy.syncRequests) != 2 || spy.syncRequests[1].RemoteAlias != "issue:42" || len(spy.bulkPRCommentsCalls) != 0 {
		t.Fatalf("issue comments routing syncRequests=%+v prCalls=%+v", spy.syncRequests, spy.bulkPRCommentsCalls)
	}

	defaultResp := call("default-collections", "sync_live", map[string]any{"repo_id": "fixture-a"})
	if defaultResp.Error != nil {
		t.Fatalf("default collections response error=%+v", defaultResp.Error)
	}
	if len(spy.bulkIssuesCalls) != 1 || len(spy.bulkWikiCalls) != 1 {
		t.Fatalf("default collections issues=%d wiki=%d", len(spy.bulkIssuesCalls), len(spy.bulkWikiCalls))
	}
	if got := structured(defaultResp).Collections; !reflect.DeepEqual(got, []string{"issues", "wiki"}) {
		t.Fatalf("default collections=%v", got)
	}

	issueParentResp := call("issue-parent-comments", "sync_live", map[string]any{"repo_id": "fixture-a", "issues": true, "comments": true})
	if issueParentResp.Error != nil {
		t.Fatalf("issue parent comments response error=%+v", issueParentResp.Error)
	}
	if len(spy.bulkIssuesCalls) != 2 || len(spy.bulkIssueCommentsCalls) != 1 || len(spy.bulkPRCommentsCalls) != 0 {
		t.Fatalf("issue parent routing issues=%d issue_comments=%d pr_comments=%d", len(spy.bulkIssuesCalls), len(spy.bulkIssueCommentsCalls), len(spy.bulkPRCommentsCalls))
	}
	if got := structured(issueParentResp).Collections; !reflect.DeepEqual(got, []string{"issues", "issue_comments"}) {
		t.Fatalf("issue parent collections=%v", got)
	}

	pullParentResp := call("pull-parent-comments", "sync_live", map[string]any{"repo_id": "fixture-a", "pulls": true, "comments": true})
	if pullParentResp.Error != nil {
		t.Fatalf("pull parent comments response error=%+v", pullParentResp.Error)
	}
	if len(spy.bulkPullsCalls) != 1 || len(spy.bulkPRCommentsCalls) != 1 {
		t.Fatalf("pull parent routing pulls=%d pr_comments=%d", len(spy.bulkPullsCalls), len(spy.bulkPRCommentsCalls))
	}
	if got := structured(pullParentResp).Collections; !reflect.DeepEqual(got, []string{"pulls", "pr_comments"}) {
		t.Fatalf("pull parent collections=%v", got)
	}

	legacyResp := call("legacy-pr-comments", "sync_live", map[string]any{"repo_id": "fixture-a", "comments": true})
	if legacyResp.Error != nil {
		t.Fatalf("legacy comments response error=%+v", legacyResp.Error)
	}
	if len(spy.bulkPRCommentsCalls) != 2 {
		t.Fatalf("legacy comments calls=%d, want 2 total", len(spy.bulkPRCommentsCalls))
	}
	if got := structured(legacyResp).Collections; !reflect.DeepEqual(got, []string{"pr_comments"}) {
		t.Fatalf("legacy collections=%v", got)
	}

	explicitResp := call("explicit-comments", "sync_live", map[string]any{"repo_id": "fixture-a", "issue_comments": true, "pr_comments": true})
	if explicitResp.Error != nil {
		t.Fatalf("explicit comments response error=%+v", explicitResp.Error)
	}
	if len(spy.bulkIssueCommentsCalls) != 2 || len(spy.bulkPRCommentsCalls) != 3 {
		t.Fatalf("explicit comment routing issue_comments=%d pr_comments=%d", len(spy.bulkIssueCommentsCalls), len(spy.bulkPRCommentsCalls))
	}

	beforeIssues := len(spy.bulkIssuesCalls)
	beforeIssueComments := len(spy.bulkIssueCommentsCalls)
	beforePulls := len(spy.bulkPullsCalls)
	beforePRComments := len(spy.bulkPRCommentsCalls)
	ambiguousResp := call("ambiguous-comments", "sync_live", map[string]any{"repo_id": "fixture-a", "issues": true, "pulls": true, "comments": true})
	if ambiguousResp.Error == nil || !strings.Contains(ambiguousResp.Error.Data.Message, "comments is ambiguous") {
		t.Fatalf("ambiguous response=%+v", ambiguousResp.Error)
	}
	conflictingResp := call("conflicting-comments", "sync_live", map[string]any{"repo_id": "fixture-a", "comments": true, "issue_comments": true})
	if conflictingResp.Error == nil || !strings.Contains(conflictingResp.Error.Data.Message, "comments cannot be combined") {
		t.Fatalf("conflicting response=%+v", conflictingResp.Error)
	}
	if len(spy.bulkIssuesCalls) != beforeIssues || len(spy.bulkIssueCommentsCalls) != beforeIssueComments || len(spy.bulkPullsCalls) != beforePulls || len(spy.bulkPRCommentsCalls) != beforePRComments {
		t.Fatalf("invalid requests called bulk service: issues=%d issue_comments=%d pulls=%d pr_comments=%d", len(spy.bulkIssuesCalls), len(spy.bulkIssueCommentsCalls), len(spy.bulkPullsCalls), len(spy.bulkPRCommentsCalls))
	}

	invalidResp := call("invalid-pr-comments", "sync_live", map[string]any{"repo_id": "fixture-a", "pr_comments": true, "remote_alias": "issue:42"})
	if invalidResp.Error == nil || !strings.Contains(invalidResp.Error.Data.Message, "pr_comments cannot target issue aliases") {
		t.Fatalf("invalid response=%+v", invalidResp.Error)
	}
	if len(spy.syncRequests) != 2 || len(spy.bulkPRCommentsCalls) != beforePRComments {
		t.Fatalf("invalid request called service: sync=%+v pr=%+v", spy.syncRequests, spy.bulkPRCommentsCalls)
	}

	targetedResp := call("targeted-pr-comments", "sync_live", map[string]any{"repo_id": "fixture-a", "pr_comments": true, "remote_alias": "pr:7"})
	if targetedResp.Error != nil {
		t.Fatalf("targeted response=%+v", targetedResp.Error)
	}
	if len(spy.syncRequests) != 2 || len(spy.bulkPRCommentsCalls) != beforePRComments+1 || spy.bulkPRCommentsCalls[len(spy.bulkPRCommentsCalls)-1].RemoteAlias != "pr:7" {
		t.Fatalf("targeted routing sync=%+v pr=%+v", spy.syncRequests, spy.bulkPRCommentsCalls)
	}

	partialResp := call("targeted-pr-comments-partial", "sync_live", map[string]any{"repo_id": "fixture-a", "pr_comments": true, "remote_alias": "pr:9"})
	if partialResp.Error != nil {
		t.Fatalf("targeted partial response error=%+v", partialResp.Error)
	}
	partial := structured(partialResp)
	if partial.SuccessCount != 1 || partial.FailureCount != 1 || len(partial.Results) != 1 || len(partial.Failures) != 1 {
		t.Fatalf("targeted partial structured result=%+v", partial)
	}
	if partial.Failures[0].FailureClass != "provider_error" || partial.Failures[0].StatusCode != 502 || partial.Failures[0].RecoveryAction != "retry" {
		t.Fatalf("targeted partial failure metadata=%+v", partial.Failures[0])
	}
	if !containsLifecycleDiagnostic(partial.Diagnostics, string(service.SyncDiagnosticTimeout)) {
		t.Fatalf("targeted partial diagnostics=%+v, want sync_timeout", partial.Diagnostics)
	}

	_ = r.Close()
	wg.Wait()
}

func TestSyncLiveJobRequestNormalizesLegacyCommentRouting(t *testing.T) {
	tests := []struct {
		name      string
		args      syncLiveArgs
		wantIssue bool
		wantPR    bool
	}{
		{name: "issue parent", args: syncLiveArgs{Issues: true, Comments: true}, wantIssue: true},
		{name: "pull parent", args: syncLiveArgs{Pulls: true, Comments: true}, wantPR: true},
		{name: "legacy no parent", args: syncLiveArgs{Comments: true}, wantPR: true},
		{name: "explicit both", args: syncLiveArgs{IssueComments: true, PRComments: true}, wantIssue: true, wantPR: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			selection, message := resolveSyncLiveCommentSelection(tt.args)
			if message != "" {
				t.Fatalf("resolveSyncLiveCommentSelection returned %q", message)
			}
			req := syncLiveJobRequest(tt.args, selection)
			if req.Comments || req.IssueComments != tt.wantIssue || req.PRComments != tt.wantPR {
				t.Fatalf("job request=%+v, want comments=false issue_comments=%t pr_comments=%t", req, tt.wantIssue, tt.wantPR)
			}
		})
	}
}

func TestMCPIndexRepoNotStaleDiagnostic(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	if err := store.AddRepository(context.Background(), cache.RepositoryBinding{RepoID: "index-repo-target", Owner: "owner", Name: "repo", APIBaseURL: "https://example.invalid/api", Scopes: []cache.RepositoryScope{cache.RepositoryScopeIssues, cache.RepositoryScopeWiki}}); err != nil {
		t.Fatal(err)
	}
	graphs := []cache.SourceGraph{
		{Source: cache.Source{RepoID: "index-repo-target", ID: "ISSUE-1", Kind: "issue", Path: "issues/1.md", Title: "Issue 1", Body: "indexable", Status: "open", ContentHash: "h1", CreatedAt: time.Date(2026, 6, 26, 10, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 6, 26, 10, 0, 0, 0, time.UTC)}},
		{Source: cache.Source{RepoID: "index-repo-target", ID: "ISSUE-2", Kind: "issue", Path: "issues/2.md", Title: "Issue 2", Body: "also indexable", Status: "open", ContentHash: "h2", CreatedAt: time.Date(2026, 6, 26, 10, 1, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 6, 26, 10, 1, 0, 0, time.UTC)}},
	}
	for _, graph := range graphs {
		if err := store.UpsertSourceGraph(context.Background(), graph); err != nil {
			t.Fatal(err)
		}
	}

	srv, r, w, stderr := newPipeServerWithToolAccess(service.New(store), ToolAccessWrite)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = srv.Serve() }()

	call := func(name string, args map[string]any) toolCallResult {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": name, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		_, _ = r.Write(append(b, '\n'))
		line, err := readLine(w)
		if err != nil {
			t.Fatalf("read %s response: %v (stderr: %s)", name, err, stderr.String())
		}
		return decodeToolCallResult(t, line)
	}

	indexResult := call("index_repo", map[string]any{"repo_id": "index-repo-target"})
	var opResult service.OperationResult
	decodeStructured(t, indexResult, &opResult)

	if opResult.Command != "index" || opResult.Status != "ok" {
		t.Fatalf("SCN-MCP-INDEX-REPO-NOT-STALE-DIAGNOSTIC: expected index outcome, got command=%q status=%q", opResult.Command, opResult.Status)
	}
	if opResult.ProcessedCount <= 0 {
		t.Fatalf("SCN-MCP-INDEX-REPO-NOT-STALE-DIAGNOSTIC: expected processed_count > 0, got %d", opResult.ProcessedCount)
	}

	raw, err := json.Marshal(opResult)
	if err != nil {
		t.Fatal(err)
	}
	var asMap map[string]any
	if err := json.Unmarshal(raw, &asMap); err != nil {
		t.Fatal(err)
	}
	for _, staleField := range []string{"stale_count", "affected_source_ids", "missing_target_ids"} {
		if _, exists := asMap[staleField]; exists {
			t.Fatalf("SCN-MCP-INDEX-REPO-NOT-STALE-DIAGNOSTIC: index_repo response contains stale-index field %q", staleField)
		}
	}

	_ = r.Close()
	wg.Wait()
}

func TestStartupDiagnosticInjection(t *testing.T) {
	diagnostic := StartupDiagnosticFromError(os.ErrPermission)
	if diagnostic.ErrorClass != "cache_path_unwritable" || !strings.Contains(diagnostic.Remediation, "chmod") || !strings.Contains(diagnostic.Remediation, "--cache-path") {
		t.Fatalf("cache_path_unwritable diagnostic=%+v", diagnostic)
	}
	srv := NewMinimalRPCHandler(diagnostic)

	initReq := request{JSONRPC: "2.0", Method: "initialize"}
	initID := json.RawMessage(`"init"`)
	initReq.ID = &initID
	initResp, ok := srv.Handle(context.Background(), initReq)
	if !ok || initResp.Error != nil {
		t.Fatalf("initialize response=%+v ok=%t", initResp, ok)
	}
	var init initResult
	if err := json.Unmarshal(initResp.Result, &init); err != nil {
		t.Fatal(err)
	}
	if init.Capabilities.Tools.StartupDiagnostic == nil || init.Capabilities.Tools.StartupDiagnostic.ErrorClass != "cache_path_unwritable" {
		t.Fatalf("initialize startup diagnostic=%+v", init.Capabilities.Tools.StartupDiagnostic)
	}

	listReq := request{JSONRPC: "2.0", Method: "tools/list"}
	listID := json.RawMessage(`"list"`)
	listReq.ID = &listID
	listResp, ok := srv.Handle(context.Background(), listReq)
	if !ok || listResp.Error != nil {
		t.Fatalf("tools/list response=%+v ok=%t", listResp, ok)
	}
	var list toolsListResult
	if err := json.Unmarshal(listResp.Result, &list); err != nil {
		t.Fatal(err)
	}
	if list.StartupDiagnostic == nil || list.StartupDiagnostic.ErrorClass == "" || list.StartupDiagnostic.Message == "" || list.StartupDiagnostic.Remediation == "" {
		t.Fatalf("tools/list startup diagnostic=%+v", list.StartupDiagnostic)
	}
	assertMinimalObservationTools(t, list.Tools)

	doctorParams := json.RawMessage(`{"name":"doctor","arguments":{}}`)
	doctorID := json.RawMessage(`"doctor"`)
	doctorReq := request{JSONRPC: "2.0", ID: &doctorID, Method: "tools/call", Params: &doctorParams}
	doctorResp, ok := srv.Handle(context.Background(), doctorReq)
	if !ok || doctorResp.Error != nil {
		t.Fatalf("doctor response=%+v ok=%t", doctorResp, ok)
	}
	var callResult toolCallResult
	if err := json.Unmarshal(doctorResp.Result, &callResult); err != nil {
		t.Fatal(err)
	}
	var doctor doctorResult
	decodeStructured(t, callResult, &doctor)
	if doctor.Status != "degraded" || len(doctor.Diagnostics) != 1 {
		t.Fatalf("doctor result=%+v", doctor)
	}
	got := doctor.Diagnostics[0]
	if got.ErrorClass != "cache_path_unwritable" || got.Message == "" || got.Remediation == "" {
		t.Fatalf("doctor diagnostic=%+v", got)
	}
}

func TestStartupDiagnosticSchemaIncompatible(t *testing.T) {
	diagnostic := StartupDiagnosticFromError(&cache.SchemaVersionError{Compat: cache.VersionCompatibility{DetectedVersion: 17, ExpectedVersion: 16, Message: "cache schema is newer than supported", Remediation: "upgrade the gitcode-mcp binary to a version that supports this schema"}})
	if diagnostic.ErrorClass != "schema_incompatible" || !strings.Contains(diagnostic.Remediation, "upgrade") || diagnostic.DetectedSchemaVersion != 17 || diagnostic.ExpectedSchemaVersion != 16 {
		t.Fatalf("schema_incompatible diagnostic=%+v", diagnostic)
	}
	srv := NewMinimalRPCHandler(diagnostic)

	initReq := request{JSONRPC: "2.0", Method: "initialize"}
	initID := json.RawMessage(`"init"`)
	initReq.ID = &initID
	initResp, ok := srv.Handle(context.Background(), initReq)
	if !ok || initResp.Error != nil {
		t.Fatalf("initialize response=%+v ok=%t", initResp, ok)
	}
	var init initResult
	if err := json.Unmarshal(initResp.Result, &init); err != nil {
		t.Fatal(err)
	}
	if init.Capabilities.Tools.StartupDiagnostic == nil || init.Capabilities.Tools.StartupDiagnostic.ErrorClass != "schema_incompatible" {
		t.Fatalf("initialize startup diagnostic=%+v", init.Capabilities.Tools.StartupDiagnostic)
	}
	if !strings.Contains(init.Capabilities.Tools.StartupDiagnostic.Remediation, "upgrade") {
		t.Fatalf("initialize startup diagnostic missing upgrade remediation: %+v", init.Capabilities.Tools.StartupDiagnostic)
	}
	if init.Capabilities.Tools.StartupDiagnostic.DetectedSchemaVersion != 17 || init.Capabilities.Tools.StartupDiagnostic.ExpectedSchemaVersion != 16 {
		t.Fatalf("initialize startup diagnostic missing schema versions: %+v", init.Capabilities.Tools.StartupDiagnostic)
	}

	listReq := request{JSONRPC: "2.0", Method: "tools/list"}
	listID := json.RawMessage(`"list"`)
	listReq.ID = &listID
	listResp, ok := srv.Handle(context.Background(), listReq)
	if !ok || listResp.Error != nil {
		t.Fatalf("tools/list response=%+v ok=%t", listResp, ok)
	}
	var list toolsListResult
	if err := json.Unmarshal(listResp.Result, &list); err != nil {
		t.Fatal(err)
	}
	if list.StartupDiagnostic == nil || list.StartupDiagnostic.ErrorClass != "schema_incompatible" || list.StartupDiagnostic.Message == "" || list.StartupDiagnostic.Remediation == "" {
		t.Fatalf("tools/list startup diagnostic=%+v", list.StartupDiagnostic)
	}
	assertMinimalObservationTools(t, list.Tools)

	doctorParams := json.RawMessage(`{"name":"doctor","arguments":{}}`)
	doctorID := json.RawMessage(`"doctor"`)
	doctorReq := request{JSONRPC: "2.0", ID: &doctorID, Method: "tools/call", Params: &doctorParams}
	doctorResp, ok := srv.Handle(context.Background(), doctorReq)
	if !ok || doctorResp.Error != nil {
		t.Fatalf("doctor response=%+v ok=%t", doctorResp, ok)
	}
	var callResult toolCallResult
	if err := json.Unmarshal(doctorResp.Result, &callResult); err != nil {
		t.Fatal(err)
	}
	var doctor doctorResult
	decodeStructured(t, callResult, &doctor)
	if doctor.Status != "degraded" || len(doctor.Diagnostics) != 1 {
		t.Fatalf("doctor result=%+v", doctor)
	}
	got := doctor.Diagnostics[0]
	if got.ErrorClass != "schema_incompatible" || got.Message == "" || got.Remediation == "" {
		t.Fatalf("doctor diagnostic=%+v", got)
	}
	if !strings.Contains(got.Remediation, "upgrade") {
		t.Fatalf("doctor diagnostic missing upgrade remediation: %+v", got)
	}
}

func TestStartupDiagnosticCacheLockContention(t *testing.T) {
	lockErr := cache.ErrLockContention{Path: "lock-test.path", Operation: "write", RepoID: "fixture-a", StartedAt: time.Date(2026, 6, 20, 10, 0, 0, 0, time.UTC), PID: 42, CachePath: "/tmp/test-cache"}
	diagnostic := StartupDiagnosticFromError(lockErr)
	if diagnostic.ErrorClass != "cache_lock_contention" || !strings.Contains(diagnostic.Remediation, "retry") {
		t.Fatalf("cache_lock_contention diagnostic=%+v", diagnostic)
	}
	srv := NewMinimalRPCHandler(diagnostic)

	initReq := request{JSONRPC: "2.0", Method: "initialize"}
	initID := json.RawMessage(`"init"`)
	initReq.ID = &initID
	initResp, ok := srv.Handle(context.Background(), initReq)
	if !ok || initResp.Error != nil {
		t.Fatalf("initialize response=%+v ok=%t", initResp, ok)
	}
	var init initResult
	if err := json.Unmarshal(initResp.Result, &init); err != nil {
		t.Fatal(err)
	}
	if init.Capabilities.Tools.StartupDiagnostic == nil || init.Capabilities.Tools.StartupDiagnostic.ErrorClass != "cache_lock_contention" {
		t.Fatalf("initialize startup diagnostic=%+v", init.Capabilities.Tools.StartupDiagnostic)
	}

	listReq := request{JSONRPC: "2.0", Method: "tools/list"}
	listID := json.RawMessage(`"list"`)
	listReq.ID = &listID
	listResp, ok := srv.Handle(context.Background(), listReq)
	if !ok || listResp.Error != nil {
		t.Fatalf("tools/list response=%+v ok=%t", listResp, ok)
	}
	var list toolsListResult
	if err := json.Unmarshal(listResp.Result, &list); err != nil {
		t.Fatal(err)
	}
	if list.StartupDiagnostic == nil || list.StartupDiagnostic.ErrorClass != "cache_lock_contention" || list.StartupDiagnostic.Message == "" || list.StartupDiagnostic.Remediation == "" {
		t.Fatalf("tools/list startup diagnostic=%+v", list.StartupDiagnostic)
	}
	assertMinimalObservationTools(t, list.Tools)

	doctorParams := json.RawMessage(`{"name":"doctor","arguments":{}}`)
	doctorID := json.RawMessage(`"doctor"`)
	doctorReq := request{JSONRPC: "2.0", ID: &doctorID, Method: "tools/call", Params: &doctorParams}
	doctorResp, ok := srv.Handle(context.Background(), doctorReq)
	if !ok || doctorResp.Error != nil {
		t.Fatalf("doctor response=%+v ok=%t", doctorResp, ok)
	}
	var callResult toolCallResult
	if err := json.Unmarshal(doctorResp.Result, &callResult); err != nil {
		t.Fatal(err)
	}
	var doctor doctorResult
	decodeStructured(t, callResult, &doctor)
	if doctor.Status != "degraded" || len(doctor.Diagnostics) != 1 {
		t.Fatalf("doctor result=%+v", doctor)
	}
	got := doctor.Diagnostics[0]
	if got.ErrorClass != "cache_lock_contention" || got.Message == "" || got.Remediation == "" {
		t.Fatalf("doctor diagnostic=%+v", got)
	}
	if !strings.Contains(got.Remediation, "retry") {
		t.Fatalf("doctor diagnostic missing retry remediation: %+v", got)
	}
}

func TestStartupDiagnosticStartupFailure(t *testing.T) {
	rawErr := errors.New("panic: secret stack trace\n/path/file.go:10\n\ncaused by: internal config error at /Users/test/.gitcode/config.yaml")
	diagnostic := StartupDiagnosticFromError(rawErr)
	if diagnostic.ErrorClass != "startup-failure" || diagnostic.Message == "" || diagnostic.Remediation == "" {
		t.Fatalf("startup-failure diagnostic=%+v", diagnostic)
	}
	if strings.Contains(diagnostic.Message, "panic") || strings.Contains(diagnostic.Message, "/path/file.go") || strings.Contains(diagnostic.Message, "stack trace") {
		t.Fatalf("startup-failure diagnostic leaked raw details=%+v", diagnostic)
	}
	srv := NewMinimalRPCHandler(diagnostic)

	initReq := request{JSONRPC: "2.0", Method: "initialize"}
	initID := json.RawMessage(`"init"`)
	initReq.ID = &initID
	initResp, ok := srv.Handle(context.Background(), initReq)
	if !ok || initResp.Error != nil {
		t.Fatalf("initialize response=%+v ok=%t", initResp, ok)
	}
	var init initResult
	if err := json.Unmarshal(initResp.Result, &init); err != nil {
		t.Fatal(err)
	}
	if init.Capabilities.Tools.StartupDiagnostic == nil || init.Capabilities.Tools.StartupDiagnostic.ErrorClass != "startup-failure" {
		t.Fatalf("initialize startup diagnostic=%+v", init.Capabilities.Tools.StartupDiagnostic)
	}
	if init.Capabilities.Tools.StartupDiagnostic.Message == "" || init.Capabilities.Tools.StartupDiagnostic.Remediation == "" {
		t.Fatalf("initialize startup diagnostic missing message/remediation: %+v", init.Capabilities.Tools.StartupDiagnostic)
	}

	listReq := request{JSONRPC: "2.0", Method: "tools/list"}
	listID := json.RawMessage(`"list"`)
	listReq.ID = &listID
	listResp, ok := srv.Handle(context.Background(), listReq)
	if !ok || listResp.Error != nil {
		t.Fatalf("tools/list response=%+v ok=%t", listResp, ok)
	}
	var list toolsListResult
	if err := json.Unmarshal(listResp.Result, &list); err != nil {
		t.Fatal(err)
	}
	if list.StartupDiagnostic == nil || list.StartupDiagnostic.ErrorClass != "startup-failure" || list.StartupDiagnostic.Message == "" || list.StartupDiagnostic.Remediation == "" {
		t.Fatalf("tools/list startup diagnostic=%+v", list.StartupDiagnostic)
	}
	assertMinimalObservationTools(t, list.Tools)

	doctorParams := json.RawMessage(`{"name":"doctor","arguments":{}}`)
	doctorID := json.RawMessage(`"doctor"`)
	doctorReq := request{JSONRPC: "2.0", ID: &doctorID, Method: "tools/call", Params: &doctorParams}
	doctorResp, ok := srv.Handle(context.Background(), doctorReq)
	if !ok || doctorResp.Error != nil {
		t.Fatalf("doctor response=%+v ok=%t", doctorResp, ok)
	}
	var callResult toolCallResult
	if err := json.Unmarshal(doctorResp.Result, &callResult); err != nil {
		t.Fatal(err)
	}
	var doctor doctorResult
	decodeStructured(t, callResult, &doctor)
	if doctor.Status != "degraded" || len(doctor.Diagnostics) != 1 {
		t.Fatalf("doctor result=%+v", doctor)
	}
	got := doctor.Diagnostics[0]
	if got.ErrorClass != "startup-failure" || got.Message == "" || got.Remediation == "" {
		t.Fatalf("doctor diagnostic=%+v", got)
	}
	if strings.Contains(got.Message, "panic") || strings.Contains(got.Message, "/path/file.go") || strings.Contains(got.Message, "stack trace") || strings.Contains(got.Message, "/Users/test") {
		t.Fatalf("doctor diagnostic leaked raw details: %+v", got)
	}
}

func TestStartupDiagnosticAllScenarios(t *testing.T) {
	tests := []struct {
		name        string
		err         error
		errorClass  string
		remediation string
	}{
		{name: "SCN-STARTUP-001", err: &cache.SchemaVersionError{Compat: cache.VersionCompatibility{Message: "cache schema is newer than supported", Remediation: "upgrade the gitcode-mcp binary to a version that supports this schema"}}, errorClass: "schema_incompatible", remediation: "upgrade"},
		{name: "SCN-STARTUP-002", err: cache.ErrLockContention{Path: "lock-test.path", Operation: "write", CachePath: "/tmp/test-cache", PID: 42, StartedAt: time.Date(2026, 6, 20, 10, 0, 0, 0, time.UTC)}, errorClass: "cache_lock_contention", remediation: "retry"},
		{name: "SCN-STARTUP-003", err: os.ErrPermission, errorClass: "cache_path_unwritable", remediation: "chmod"},
		{name: "SCN-STARTUP-004", err: errors.New("internal config error"), errorClass: "startup-failure", remediation: "gitcode-mcp doctor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			diagnostic := StartupDiagnosticFromError(tt.err)
			if diagnostic.ErrorClass != tt.errorClass {
				t.Fatalf("factory errorClass = %q, want %q", diagnostic.ErrorClass, tt.errorClass)
			}
			if diagnostic.Message == "" {
				t.Fatalf("factory message is empty")
			}
			if !strings.Contains(diagnostic.Remediation, tt.remediation) {
				t.Fatalf("factory remediation=%q does not contain %q", diagnostic.Remediation, tt.remediation)
			}
			srv := NewMinimalRPCHandler(diagnostic)

			listReq := request{JSONRPC: "2.0", Method: "tools/list"}
			listID := json.RawMessage(`"list"`)
			listReq.ID = &listID
			listResp, ok := srv.Handle(context.Background(), listReq)
			if !ok || listResp.Error != nil {
				t.Fatalf("tools/list response=%+v ok=%t", listResp, ok)
			}
			var list toolsListResult
			if err := json.Unmarshal(listResp.Result, &list); err != nil {
				t.Fatal(err)
			}
			if list.StartupDiagnostic == nil || list.StartupDiagnostic.ErrorClass != tt.errorClass {
				t.Fatalf("tools/list startup diagnostic errorClass=%q", list.StartupDiagnostic.ErrorClass)
			}
			if list.StartupDiagnostic.Message == "" {
				t.Fatalf("tools/list startup diagnostic message is empty")
			}
			if !strings.Contains(list.StartupDiagnostic.Remediation, tt.remediation) {
				t.Fatalf("tools/list startup diagnostic remediation=%q does not contain %q", list.StartupDiagnostic.Remediation, tt.remediation)
			}
			assertMinimalObservationTools(t, list.Tools)

			doctorParams := json.RawMessage(`{"name":"doctor","arguments":{}}`)
			doctorID := json.RawMessage(`"doctor"`)
			doctorReq := request{JSONRPC: "2.0", ID: &doctorID, Method: "tools/call", Params: &doctorParams}
			doctorResp, ok := srv.Handle(context.Background(), doctorReq)
			if !ok || doctorResp.Error != nil {
				t.Fatalf("doctor response=%+v ok=%t", doctorResp, ok)
			}
			var callResult toolCallResult
			if err := json.Unmarshal(doctorResp.Result, &callResult); err != nil {
				t.Fatal(err)
			}
			var doctor doctorResult
			decodeStructured(t, callResult, &doctor)
			if doctor.Status != "degraded" {
				t.Fatalf("doctor status=%q", doctor.Status)
			}
			if len(doctor.Diagnostics) != 1 {
				t.Fatalf("doctor diagnostics count=%d", len(doctor.Diagnostics))
			}
			got := doctor.Diagnostics[0]
			if got.ErrorClass != tt.errorClass {
				t.Fatalf("doctor diagnostic errorClass=%q, want %q", got.ErrorClass, tt.errorClass)
			}
			if got.Message == "" {
				t.Fatalf("doctor diagnostic message is empty")
			}
			if !strings.Contains(got.Remediation, tt.remediation) {
				t.Fatalf("doctor diagnostic remediation=%q does not contain %q", got.Remediation, tt.remediation)
			}
		})
	}
}

func TestStartupDiagnosticRemediationText(t *testing.T) {
	schemaDiag := StartupDiagnosticFromError(&cache.SchemaVersionError{Compat: cache.VersionCompatibility{Message: "cache schema is newer than supported", Remediation: "upgrade the gitcode-mcp binary to a version that supports this schema"}})
	if schemaDiag.ErrorClass != "schema_incompatible" || !strings.Contains(schemaDiag.Remediation, "upgrade") {
		t.Fatalf("schema diagnostic=%+v", schemaDiag)
	}

	genericDiag := StartupDiagnosticFromError(errors.New("panic: secret stack trace\n/path/file.go:10"))
	if genericDiag.ErrorClass != "startup-failure" || strings.Contains(genericDiag.Message, "panic") || strings.Contains(genericDiag.Message, "/path/file.go") || genericDiag.Remediation == "" {
		t.Fatalf("generic diagnostic leaked raw details=%+v", genericDiag)
	}
}

func TestMCPReadToolParityOverStdio(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	srv, r, w, stderr := newPipeServer(service.New(store))
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = srv.Serve()
	}()
	call := func(name string, args map[string]any) toolCallResult {
		t.Helper()
		req := map[string]any{"jsonrpc": "2.0", "id": name, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}}
		b, _ := json.Marshal(req)
		_, _ = r.Write(append(b, '\n'))
		line, err := readLine(w)
		if err != nil {
			t.Fatalf("read %s response: %v (stderr: %s)", name, err, stderr.String())
		}
		return decodeToolCallResult(t, line)
	}
	assertReadToolParity(t, call)
	_ = r.Close()
	wg.Wait()
}

func TestMCPReadToolParityOverHTTPSSE(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	transport := NewHTTPSSETransport(NewRPCHandler(service.New(store)), ServerConfig{ReadinessProbe: func(context.Context) Readiness { return Readiness{Ready: true} }, SessionID: func() string { return "parity-session" }})
	server := httptest.NewServer(transport.Handler())
	defer server.Close()
	sseResp, endpoint, events := openSSE(t, server.URL+"/sse")
	defer sseResp.Body.Close()
	call := func(name string, args map[string]any) toolCallResult {
		t.Helper()
		postJSON(t, server.URL+endpoint, map[string]any{"jsonrpc": "2.0", "id": name, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		resp := readSSEMessage(t, events)
		if resp.Error != nil {
			t.Fatalf("%s returned error: %+v", name, resp.Error)
		}
		line, _ := json.Marshal(resp)
		return decodeToolCallResult(t, line)
	}
	assertReadToolParity(t, call)
}

func assertReadToolParity(t *testing.T, call func(string, map[string]any) toolCallResult) {
	t.Helper()
	cacheStatus := call("cache_status", map[string]any{"repo_id": "fixture-a"})
	var status service.CacheStatusResult
	decodeStructured(t, cacheStatus, &status)
	if status.RepoID != "fixture-a" || status.Chunks < 2 || status.SyncEvents < 2 {
		t.Fatalf("cache_status parity mismatch: %+v", status)
	}
	listed := call("list_sources", map[string]any{"repo_id": "fixture-a", "kind": "issue"})
	var sources service.ListSourcesResult
	decodeStructured(t, listed, &sources)
	if len(sources.Results) == 0 || sources.Results[0].Kind != "issue" {
		t.Fatalf("list_sources parity mismatch: %+v", sources)
	}
	if sources.Results[0].StableSourceID != "ISSUE-42" || sources.Results[0].IssueNumber != 42 || !strings.Contains(listed.Content[0].Text, "stable_source_id=ISSUE-42 issue_number=42") {
		t.Fatalf("list_sources issue identity mismatch: structured=%+v text=%q", sources.Results[0], listed.Content[0].Text)
	}
	got := call("get_source", map[string]any{"repo_id": "fixture-a", "id": "issue:42"})
	var record service.SourceRecord
	decodeStructured(t, got, &record)
	if record.ID != "ISSUE-42" || record.StableSourceID != "ISSUE-42" || record.IssueNumber != 42 || record.Kind != "issue" || !strings.Contains(got.Content[0].Text, "stable_source_id=ISSUE-42 issue_number=42") {
		t.Fatalf("get_source parity mismatch: %+v", record)
	}
	syncStatus := call("sync_status", map[string]any{"repo_id": "fixture-a"})
	var syncSummary service.SyncStatusSummaryResult
	decodeStructured(t, syncStatus, &syncSummary)
	if syncSummary.RepoID != "fixture-a" || syncSummary.FreshCount == 0 || syncSummary.CacheEmpty {
		t.Fatalf("sync_status parity mismatch: %+v", syncSummary)
	}
	chunks := call("list_chunks", map[string]any{"repo_id": "fixture-a", "source_id": "ISSUE-42"})
	var listedChunks service.ChunkQueryResult
	decodeStructured(t, chunks, &listedChunks)
	if len(listedChunks.Chunks) == 0 || listedChunks.Chunks[0].SourceID != "ISSUE-42" {
		t.Fatalf("list_chunks parity mismatch: %+v", listedChunks)
	}
	searchedChunks := call("search_chunks", map[string]any{"repo_id": "fixture-a", "query": "parity"})
	var chunkSearch service.ChunkQueryResult
	decodeStructured(t, searchedChunks, &chunkSearch)
	if chunkSearch.SearchMode != service.SearchModeFullText || len(chunkSearch.Chunks) == 0 {
		t.Fatalf("search_chunks parity mismatch: %+v", chunkSearch)
	}
	searchedSources := call("search_sources", map[string]any{"repo_id": "fixture-a", "query": "parity", "kind": "wiki"})
	var sourceSearch service.SearchSourcesResult
	decodeStructured(t, searchedSources, &sourceSearch)
	if sourceSearch.SearchMode != service.SearchModeFullText || len(sourceSearch.Results) == 0 || sourceSearch.Results[0].Kind != "wiki" {
		t.Fatalf("search_sources parity mismatch: %+v", sourceSearch)
	}
}

func decodeToolCallResult(t *testing.T, line json.RawMessage) toolCallResult {
	t.Helper()
	var resp response
	if err := json.Unmarshal(line, &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Error != nil {
		t.Fatalf("tool returned error: %+v", resp.Error)
	}
	var result toolCallResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("decode tool result: %v", err)
	}
	if len(result.Content) == 0 {
		t.Fatalf("tool result missing content: %+v", result)
	}
	return result
}

func decodeStructured(t *testing.T, result toolCallResult, target any) {
	t.Helper()
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatalf("decode structured content: %v", err)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func containsLifecycleDiagnostic(values []lifecycleDiagnostic, code string) bool {
	for _, value := range values {
		if value.Code == code {
			return true
		}
	}
	return false
}

func TestFramingAndErrors(t *testing.T) {
	store := populatedStore(t)
	svc := service.New(store)
	defer store.Close()

	t.Run("invalid JSON returns -32700", func(t *testing.T) {
		srv, r, w, stderr := newPipeServer(svc)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); _ = srv.Serve() }()

		_, _ = r.Write([]byte("not json at all\n"))
		line, _ := readLine(w)
		var resp response
		json.Unmarshal(line, &resp)
		if resp.Error == nil || resp.Error.Code != -32700 {
			t.Fatalf("expected -32700, got %+v (stderr=%s)", resp.Error, stderr.String())
		}

		r.Close()
		wg.Wait()
	})

	t.Run("EOF exits cleanly", func(t *testing.T) {
		srv, r, _, _ := newPipeServer(svc)
		r.Close()
		if err := srv.Serve(); err != nil {
			t.Fatalf("Serve on EOF returns: %v", err)
		}
	})

	t.Run("no-id notification writes no response", func(t *testing.T) {
		srv, r, w, stderr := newPipeServer(svc)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); _ = srv.Serve() }()

		notification := `{"jsonrpc":"2.0","method":"initialized"}`
		_, _ = r.Write([]byte(notification + "\n"))
		_, _ = r.Write([]byte(`{"jsonrpc":"2.0","id":99,"method":"initialize"}` + "\n"))

		line, err := readLine(w)
		if err != nil {
			t.Fatalf("expected response for id=99: %v (stderr=%s)", err, stderr.String())
		}
		var resp response
		json.Unmarshal(line, &resp)
		if resp.ID == nil {
			t.Fatalf("expected id=99 response, got nil-id: %+v", resp)
		}
		rawID, _ := json.Marshal(99)
		if !bytes.Equal([]byte(*resp.ID), rawID) {
			t.Fatalf("id mismatch, got %s want 99", string(*resp.ID))
		}

		r.Close()
		wg.Wait()
	})

	t.Run("request ids preserved on success", func(t *testing.T) {
		srv, r, w, _ := newPipeServer(svc)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); _ = srv.Serve() }()

		_, _ = r.Write([]byte(`{"jsonrpc":"2.0","id":"my-custom-id-123","method":"initialize"}` + "\n"))
		line, _ := readLine(w)
		var resp response
		json.Unmarshal(line, &resp)
		if resp.ID == nil || string(*resp.ID) != `"my-custom-id-123"` {
			t.Fatalf("id not preserved: %s", string(*resp.ID))
		}

		r.Close()
		wg.Wait()
	})

	t.Run("request ids preserved on error", func(t *testing.T) {
		srv, r, w, _ := newPipeServer(svc)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); _ = srv.Serve() }()

		_, _ = r.Write([]byte(`{"jsonrpc":"2.0","id":"err-456","method":"unknown_method"}` + "\n"))
		line, _ := readLine(w)
		var resp response
		json.Unmarshal(line, &resp)
		if resp.Error == nil || resp.Error.Code != -32601 {
			t.Fatalf("expected -32601, got %+v", resp.Error)
		}
		if resp.ID == nil || string(*resp.ID) != `"err-456"` {
			t.Fatalf("id not preserved on error: %s", string(*resp.ID))
		}

		r.Close()
		wg.Wait()
	})

	t.Run("batch requests return -32600", func(t *testing.T) {
		srv, r, w, _ := newPipeServer(svc)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); _ = srv.Serve() }()

		_, _ = r.Write([]byte(`[{"jsonrpc":"2.0","method":"initialize"}]` + "\n"))
		line, err := readLine(w)
		if err != nil {
			t.Fatalf("read response: %v", err)
		}
		var resp response
		json.Unmarshal(line, &resp)
		if resp.Error == nil || resp.Error.Code != -32600 {
			t.Fatalf("expected -32600 for batch, got %+v", resp.Error)
		}

		r.Close()
		wg.Wait()
	})

	t.Run("unknown tool returns -32601", func(t *testing.T) {
		srv, r, w, _ := newPipeServer(svc)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); _ = srv.Serve() }()

		send := func(req map[string]any) {
			b, _ := json.Marshal(req)
			_, _ = r.Write(append(b, '\n'))
		}
		send(map[string]any{
			"jsonrpc": "2.0", "id": 50, "method": "tools/call",
			"params": map[string]any{"name": "nonexistent_tool", "arguments": map[string]any{"repo_id": "fixture-a"}},
		})
		line, _ := readLine(w)
		var resp response
		json.Unmarshal(line, &resp)
		if resp.Error == nil || resp.Error.Code != -32601 {
			t.Fatalf("expected -32601, got %+v", resp.Error)
		}

		r.Close()
		wg.Wait()
	})

	t.Run("initialized with id returns -32601", func(t *testing.T) {
		srv, r, w, _ := newPipeServer(svc)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); _ = srv.Serve() }()

		_, _ = r.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialized"}` + "\n"))
		line, _ := readLine(w)
		var resp response
		json.Unmarshal(line, &resp)
		if resp.Error == nil || resp.Error.Code != -32601 {
			t.Fatalf("expected -32601, got %+v", resp.Error)
		}

		r.Close()
		wg.Wait()
	})

	t.Run("domain error not_found maps to -32000", func(t *testing.T) {
		srv, r, w, _ := newPipeServer(svc)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); _ = srv.Serve() }()

		send := func(req map[string]any) {
			b, _ := json.Marshal(req)
			_, _ = r.Write(append(b, '\n'))
		}
		send(map[string]any{
			"jsonrpc": "2.0", "id": 60, "method": "tools/call",
			"params": map[string]any{"name": "get_source", "arguments": map[string]any{"repo_id": "fixture-a", "id": "NONEXISTENT"}},
		})
		line, _ := readLine(w)
		var resp response
		json.Unmarshal(line, &resp)
		if resp.Error == nil || resp.Error.Code != -32000 {
			t.Fatalf("expected -32000, got %+v", resp.Error)
		}
		if resp.Error.Data == nil || resp.Error.Data.Code != "not_found" {
			t.Fatalf("expected data.code=not_found, got %+v", resp.Error)
		}

		r.Close()
		wg.Wait()
	})

	t.Run("domain error cache_empty maps to -32000", func(t *testing.T) {
		emptyStore, err := cache.NewInMemorySQLiteStore(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer emptyStore.Close()
		if err := emptyStore.AddRepository(context.Background(), cache.RepositoryBinding{RepoID: "fixture-a", Owner: "owner-a", Name: "repo-a", APIBaseURL: "https://example.invalid/api", Scopes: []cache.RepositoryScope{cache.RepositoryScopeIssues, cache.RepositoryScopeWiki}}); err != nil {
			t.Fatal(err)
		}
		emptySvc := service.New(emptyStore)

		srv, r, w, _ := newPipeServer(emptySvc)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); _ = srv.Serve() }()

		send := func(req map[string]any) {
			b, _ := json.Marshal(req)
			_, _ = r.Write(append(b, '\n'))
		}
		send(map[string]any{
			"jsonrpc": "2.0", "id": 61, "method": "tools/call",
			"params": map[string]any{"name": "list_sources", "arguments": map[string]any{"repo_id": "fixture-a"}},
		})
		line, _ := readLine(w)
		var resp response
		json.Unmarshal(line, &resp)
		if resp.Error == nil || resp.Error.Code != -32000 {
			t.Fatalf("expected -32000, got %+v", resp.Error)
		}
		if resp.Error.Data == nil || resp.Error.Data.Code != "cache_empty" {
			t.Fatalf("expected data.code=cache_empty, got %+v", resp.Error)
		}

		r.Close()
		wg.Wait()
	})

	t.Run("diagnostics on stderr not stdout", func(t *testing.T) {
		srv, r, w, stderr := newPipeServer(svc)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); _ = srv.Serve() }()

		_, _ = r.Write([]byte(`{"jsonrpc":"2.0","id":99,"method":"tools/call","params":{"name":"get_source","arguments":{"repo_id":"fixture-a","id":"NONEXISTENT"}}}` + "\n"))
		line, _ := readLine(w)
		if !strings.Contains(string(line), "jsonrpc") {
			t.Fatalf("stdout response missing jsonrpc field: %s", string(line))
		}
		if bytes.Contains(line, []byte("mcp:")) {
			t.Fatalf("stdout unexpectedly contains diagnostics: %s", string(line))
		}
		_ = stderr.String()

		r.Close()
		wg.Wait()
	})
}

func newPipeServer(svc serviceInterface) (*Server, io.ReadWriteCloser, io.ReadWriteCloser, *bytes.Buffer) {
	return newPipeServerWithToolAccess(svc, ToolAccessRead)
}

func newPipeServerWithToolAccess(svc serviceInterface, access ToolAccess) (*Server, io.ReadWriteCloser, io.ReadWriteCloser, *bytes.Buffer) {
	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	stderr := &bytes.Buffer{}
	srv := NewWithToolAccess(serverR, serverW, stderr, svc, nil, access)
	conn := &pipeConn{Reader: clientR, Writer: clientW}
	return srv, conn, conn, stderr
}

func expectedToolNamesForAccess(access ToolAccess) []string {
	names := make([]string, 0, len(toolListOrder))
	for _, name := range toolListOrder {
		if normalizeToolAccess(access) == ToolAccessRead && writeToolNames[name] {
			continue
		}
		names = append(names, name)
	}
	return names
}

type pipeConn struct {
	io.Reader
	io.Writer
	closed bool
	mu     sync.Mutex
}

func (c *pipeConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	if rc, ok := c.Reader.(io.ReadCloser); ok {
		rc.Close()
	}
	if wc, ok := c.Writer.(io.WriteCloser); ok {
		wc.Close()
	}
	return nil
}

func openSSE(t *testing.T, url string) (*http.Response, string, <-chan response) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("sse status=%d content_type=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	scanner := bufio.NewScanner(resp.Body)
	var endpoint string
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			endpoint = strings.TrimPrefix(line, "data: ")
		}
		if line == "" && endpoint != "" {
			break
		}
	}
	if endpoint == "" {
		t.Fatal("missing endpoint event")
	}
	events := make(chan response, 8)
	go func() {
		var data string
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "data: ") {
				data = strings.TrimPrefix(line, "data: ")
			}
			if line == "" && data != "" {
				var resp response
				if err := json.Unmarshal([]byte(data), &resp); err == nil {
					events <- resp
				}
				data = ""
			}
		}
		close(events)
	}()
	return resp, endpoint, events
}

func readSSEMessage(t *testing.T, events <-chan response) response {
	t.Helper()
	select {
	case resp, ok := <-events:
		if !ok {
			t.Fatal("sse stream closed")
		}
		return resp
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for sse message")
	}
	return response{}
}

func postJSON(t *testing.T, url string, body any) {
	t.Helper()
	if status := postJSONStatus(t, url, body); status != http.StatusAccepted {
		t.Fatalf("post status=%d", status)
	}
}

func postJSONStatus(t *testing.T, url string, body any) int {
	t.Helper()
	status, _ := postJSONTransportError(t, url, body)
	return status
}

func postJSONTransportError(t *testing.T, url string, body any) (int, transportError) {
	t.Helper()
	b, _ := json.Marshal(body)
	return postRaw(t, url, string(b))
}

func postRaw(t *testing.T, url string, body string) (int, transportError) {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var terr transportError
	if resp.StatusCode != http.StatusAccepted {
		_ = json.NewDecoder(resp.Body).Decode(&terr)
	}
	return resp.StatusCode, terr
}

func logWriter(w io.Writer) *log.Logger {
	return log.New(w, "", 0)
}

type synchronizedLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *synchronizedLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *synchronizedLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func readLine(r io.Reader) (json.RawMessage, error) {
	buf := make([]byte, 0, 4096)
	for {
		var b [1]byte
		_, err := r.Read(b[:])
		if err != nil {
			return nil, err
		}
		if b[0] == '\n' {
			return json.RawMessage(buf), nil
		}
		buf = append(buf, b[0])
	}
}

func TestHTTPSSETransportSessionFlow(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	var logs synchronizedLogBuffer
	transport := NewHTTPSSETransport(NewRPCHandler(service.New(store)), ServerConfig{
		ReadinessProbe: func(context.Context) Readiness { return Readiness{Ready: true} },
		Logger:         logWriter(&logs),
		RequestID:      func() string { return "generated-request" },
		SessionID:      func() string { return "session-a" },
	})
	server := httptest.NewServer(transport.Handler())
	defer server.Close()

	healthReq, _ := http.NewRequest(http.MethodGet, server.URL+"/health", nil)
	healthReq.Header.Set("X-Request-ID", "health-id")
	healthResp, err := http.DefaultClient.Do(healthReq)
	if err != nil {
		t.Fatal(err)
	}
	if healthResp.StatusCode != http.StatusOK || healthResp.Header.Get("X-Request-ID") != "health-id" {
		t.Fatalf("health status=%d request_id=%q", healthResp.StatusCode, healthResp.Header.Get("X-Request-ID"))
	}
	_ = healthResp.Body.Close()

	readyResp, err := http.Get(server.URL + "/ready")
	if err != nil {
		t.Fatal(err)
	}
	if readyResp.StatusCode != http.StatusOK || readyResp.Header.Get("X-Request-ID") != "generated-request" {
		t.Fatalf("ready status=%d request_id=%q", readyResp.StatusCode, readyResp.Header.Get("X-Request-ID"))
	}
	_ = readyResp.Body.Close()

	badMethodResp, err := http.Post(server.URL+"/sse", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	if badMethodResp.StatusCode != http.StatusMethodNotAllowed || badMethodResp.Header.Get("X-Request-ID") != "generated-request" {
		t.Fatalf("sse bad method status=%d request_id=%q", badMethodResp.StatusCode, badMethodResp.Header.Get("X-Request-ID"))
	}
	_ = badMethodResp.Body.Close()

	sseResp, endpoint, events := openSSE(t, server.URL+"/sse")
	defer sseResp.Body.Close()
	if endpoint != "/message?session_id=session-a" {
		t.Fatalf("endpoint = %q", endpoint)
	}

	postJSON(t, server.URL+endpoint, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize"})
	resp := readSSEMessage(t, events)
	if resp.ID == nil || string(*resp.ID) != "1" || resp.Error != nil {
		t.Fatalf("initialize response = %+v", resp)
	}
	var init initResult
	if err := json.Unmarshal(resp.Result, &init); err != nil || init.ServerInfo.Name != "gitcode-mcp" {
		t.Fatalf("init result=%s err=%v", string(resp.Result), err)
	}

	postJSON(t, server.URL+endpoint, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "get_source", "arguments": map[string]any{"repo_id": "fixture-a", "id": "DOC-123"}}})
	toolResp := readSSEMessage(t, events)
	if toolResp.ID == nil || string(*toolResp.ID) != "2" || toolResp.Error != nil {
		t.Fatalf("tool response = %+v", toolResp)
	}
	if !strings.Contains(logs.String(), "request_id=health-id") {
		t.Fatalf("logs missing request id: %q", logs.String())
	}
}

func TestMCPRuntimeLockContentionErrorMapping(t *testing.T) {
	started := time.Date(2026, 6, 20, 10, 0, 0, 0, time.UTC)
	secretPath := "/Users/private-user/workspace/cache.db.lock"
	lockErr := cache.ErrLockContention{Path: secretPath, HolderHint: "holder at " + secretPath, Operation: "sync-index", RepoID: "fixture-a", StartedAt: started, PID: 42, CachePath: "file:" + secretPath + "?token=secret#fragment"}
	store := populatedStore(t)
	defer store.Close()
	svc := &lockContentionService{serviceInterface: service.New(store), err: fmt.Errorf("cache %s unavailable: %w", secretPath, lockErr)}

	srv, r, w, stderr := newPipeServer(svc)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = srv.Serve() }()
	req := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "list_sources", "arguments": map[string]any{"repo_id": "fixture-a"}}}
	b, _ := json.Marshal(req)
	_, _ = r.Write(append(b, '\n'))
	line, err := readLine(w)
	if err != nil {
		t.Fatalf("read response: %v (stderr: %s)", err, stderr.String())
	}
	var resp response
	if err := json.Unmarshal(line, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Error == nil || resp.Error.Data == nil || resp.Error.Data.Code != "cache_owned" || resp.Error.Data.Operation != "sync-index" || resp.Error.Data.RepoID != "fixture-a" || resp.Error.Data.PID != 42 || resp.Error.Data.StartedAt == "" || !strings.HasPrefix(resp.Error.Data.CacheRef, "cache-") {
		t.Fatalf("lock error response = %+v", resp.Error)
	}
	encoded, _ := json.Marshal(resp)
	if strings.Contains(string(encoded), secretPath) || strings.Contains(string(encoded), "token=secret") || strings.Contains(string(encoded), "#fragment") {
		t.Fatalf("MCP response leaked private lock metadata: %s", encoded)
	}
	_ = r.Close()
	wg.Wait()
}

func TestMCPSyncLiveStopsOnWriterAdmissionFailure(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	lockErr := cache.ErrLockContention{Path: "redacted.lock", Operation: "other-sync", RepoID: "fixture-a", StartedAt: time.Date(2026, 8, 18, 12, 0, 0, 0, time.UTC), PID: 42, CachePath: ":memory:"}
	svc := &bulkLockContentionService{serviceInterface: service.New(store), err: lockErr}
	handler := NewRPCHandlerWithToolAccess(svc, ToolAccessWrite)
	id := json.RawMessage(`1`)
	params := json.RawMessage(`{"name":"sync_live","arguments":{"repo_id":"fixture-a","issues":true,"pulls":true}}`)
	resp, ok := handler.Handle(context.Background(), request{JSONRPC: "2.0", ID: &id, Method: "tools/call", Params: &params})
	if !ok || resp == nil || resp.Error == nil || resp.Error.Data == nil {
		t.Fatalf("response=%+v ok=%t", resp, ok)
	}
	if resp.Error.Data.Code != "cache_busy" || resp.Error.Data.Operation != "other-sync" || resp.Error.Data.RepoID != "fixture-a" {
		t.Fatalf("error=%+v", resp.Error)
	}
	if svc.issueCalls != 1 || svc.pullCalls != 0 {
		t.Fatalf("issue calls=%d pull calls=%d, want fail-fast", svc.issueCalls, svc.pullCalls)
	}
}

func TestHTTPSSEReadinessLockContention(t *testing.T) {
	secretPath := "/Users/private-user/workspace/cache.db.lock"
	lockErr := cache.ErrLockContention{Path: secretPath, HolderHint: "holder at " + secretPath, Operation: "migration", StartedAt: time.Date(2026, 6, 20, 10, 0, 0, 0, time.UTC), PID: 42, CachePath: "file:" + secretPath + "?token=secret#fragment"}
	store := populatedStore(t)
	defer store.Close()
	transport := NewHTTPSSETransport(NewRPCHandler(service.New(store)), ServerConfig{ReadinessProbe: func(context.Context) Readiness { return LockContentionReadiness(lockErr) }})
	server := httptest.NewServer(transport.Handler())
	defer server.Close()

	healthResp, err := http.Get(server.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	if healthResp.StatusCode != http.StatusOK {
		t.Fatalf("health status=%d", healthResp.StatusCode)
	}
	_ = healthResp.Body.Close()

	readyResp, err := http.Get(server.URL + "/ready")
	if err != nil {
		t.Fatal(err)
	}
	defer readyResp.Body.Close()
	var ready Readiness
	if err := json.NewDecoder(readyResp.Body).Decode(&ready); err != nil {
		t.Fatal(err)
	}
	if readyResp.StatusCode != http.StatusServiceUnavailable || ready.Code != "migration_blocked" || ready.ErrorData == nil || ready.ErrorData.Code != "migration_blocked" {
		t.Fatalf("ready status=%d body=%+v", readyResp.StatusCode, ready)
	}
	encoded, _ := json.Marshal(ready)
	if strings.Contains(string(encoded), secretPath) || strings.Contains(string(encoded), "token=secret") || strings.Contains(string(encoded), "#fragment") || !strings.Contains(string(encoded), "cache_ref") {
		t.Fatalf("readiness response is not a path-free typed projection: %s", encoded)
	}
}

func TestHTTPSSECancelledSessionDoesNotBlockOtherClient(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	ids := []string{"session-cancel", "session-live"}
	transport := NewHTTPSSETransport(NewRPCHandler(service.New(store)), ServerConfig{SessionID: func() string {
		id := ids[0]
		ids = ids[1:]
		return id
	}})
	server := httptest.NewServer(transport.Handler())
	defer server.Close()

	sseCancel, endpointCancel, eventsCancel := openSSE(t, server.URL+"/sse")
	sseLive, endpointLive, eventsLive := openSSE(t, server.URL+"/sse")
	defer sseLive.Body.Close()
	_ = sseCancel.Body.Close()
	time.Sleep(20 * time.Millisecond)
	closed := postJSONStatus(t, server.URL+endpointCancel, map[string]any{"jsonrpc": "2.0", "id": "cancelled", "method": "tools/call", "params": map[string]any{"name": "list_sources", "arguments": map[string]any{"repo_id": "fixture-a"}}})
	if closed != http.StatusNotFound {
		t.Fatalf("closed post status=%d", closed)
	}
	select {
	case resp, ok := <-eventsCancel:
		if ok {
			t.Fatalf("cancelled session received response: %+v", resp)
		}
	default:
	}

	postJSON(t, server.URL+endpointLive, map[string]any{"jsonrpc": "2.0", "id": "live", "method": "tools/call", "params": map[string]any{"name": "list_sources", "arguments": map[string]any{"repo_id": "fixture-a"}}})
	liveResp := readSSEMessage(t, eventsLive)
	if liveResp.ID == nil || string(*liveResp.ID) != `"live"` || liveResp.Error != nil {
		t.Fatalf("live response = %+v", liveResp)
	}
}

func TestHTTPSSETransportDeduplicatesSessionIDs(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	transport := NewHTTPSSETransport(NewRPCHandler(service.New(store)), ServerConfig{SessionID: func() string { return "same-session" }})
	server := httptest.NewServer(transport.Handler())
	defer server.Close()

	sseA, endpointA, eventsA := openSSE(t, server.URL+"/sse")
	defer sseA.Body.Close()
	sseB, endpointB, eventsB := openSSE(t, server.URL+"/sse")
	defer sseB.Body.Close()
	if endpointA != "/message?session_id=same-session" || endpointB != "/message?session_id=same-session-2" {
		t.Fatalf("endpoints = %q %q", endpointA, endpointB)
	}
	postJSON(t, server.URL+endpointA, map[string]any{"jsonrpc": "2.0", "id": "a", "method": "initialize"})
	postJSON(t, server.URL+endpointB, map[string]any{"jsonrpc": "2.0", "id": "b", "method": "initialize"})
	respA := readSSEMessage(t, eventsA)
	respB := readSSEMessage(t, eventsB)
	if respA.ID == nil || string(*respA.ID) != `"a"` || respB.ID == nil || string(*respB.ID) != `"b"` {
		t.Fatalf("responses crossed: %+v %+v", respA, respB)
	}
}

func TestHTTPSSETransportSessionErrorsAndMultiClient(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	ids := []string{"session-a", "session-b"}
	var idMu sync.Mutex
	var logs synchronizedLogBuffer
	transport := NewHTTPSSETransport(NewRPCHandler(service.New(store)), ServerConfig{
		Logger: logWriter(&logs),
		SessionID: func() string {
			idMu.Lock()
			defer idMu.Unlock()
			id := ids[0]
			ids = ids[1:]
			return id
		},
	})
	server := httptest.NewServer(transport.Handler())
	defer server.Close()

	missing, missingErr := postJSONTransportError(t, server.URL+"/message", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize"})
	if missing != http.StatusBadRequest || missingErr.Error.Code != "missing_session" {
		t.Fatalf("missing session status=%d error=%+v", missing, missingErr)
	}
	unknown, unknownErr := postJSONTransportError(t, server.URL+"/message?session_id=missing", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize"})
	if unknown != http.StatusNotFound || unknownErr.Error.Code != "unknown_session" {
		t.Fatalf("unknown session status=%d error=%+v", unknown, unknownErr)
	}
	if !strings.Contains(logs.String(), "code=missing_session") || !strings.Contains(logs.String(), "session_id=missing") || !strings.Contains(logs.String(), "code=unknown_session") {
		t.Fatalf("logs missing transport errors: %q", logs.String())
	}

	sseA, endpointA, eventsA := openSSE(t, server.URL+"/sse")
	defer sseA.Body.Close()
	sseB, endpointB, eventsB := openSSE(t, server.URL+"/sse")
	defer sseB.Body.Close()
	if endpointA == endpointB {
		t.Fatalf("duplicate endpoints: %q", endpointA)
	}
	duplicateBodyStatus, duplicateBodyErr := postRaw(t, server.URL+endpointA, `{"jsonrpc":"2.0","id":7,"method":"initialize"} {"jsonrpc":"2.0","id":8,"method":"initialize"}`)
	if duplicateBodyStatus != http.StatusBadRequest || duplicateBodyErr.Error.Code != "invalid_json" {
		t.Fatalf("duplicate body status=%d error=%+v", duplicateBodyStatus, duplicateBodyErr)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		postJSON(t, server.URL+endpointA, map[string]any{"jsonrpc": "2.0", "id": "a", "method": "tools/call", "params": map[string]any{"name": "list_sources", "arguments": map[string]any{"repo_id": "fixture-a"}}})
	}()
	go func() {
		defer wg.Done()
		postJSON(t, server.URL+endpointB, map[string]any{"jsonrpc": "2.0", "id": "b", "method": "tools/call", "params": map[string]any{"name": "tools/list"}})
	}()
	wg.Wait()
	respA := readSSEMessage(t, eventsA)
	respB := readSSEMessage(t, eventsB)
	if respA.ID == nil || string(*respA.ID) != `"a"` {
		t.Fatalf("session a response crossed: %+v", respA)
	}
	if respB.ID == nil || string(*respB.ID) != `"b"` {
		t.Fatalf("session b response crossed: %+v", respB)
	}

	_ = sseA.Body.Close()
	time.Sleep(20 * time.Millisecond)
	closed := postJSONStatus(t, server.URL+endpointA, map[string]any{"jsonrpc": "2.0", "id": 3, "method": "initialize"})
	if closed != http.StatusNotFound {
		t.Fatalf("closed session status=%d", closed)
	}
}

type lockContentionService struct {
	serviceInterface
	err error
}

func (s *lockContentionService) ListSources(context.Context, service.ListSourcesRequest) (service.ListSourcesResult, error) {
	return service.ListSourcesResult{}, s.err
}

type bulkLockContentionService struct {
	serviceInterface
	err        error
	issueCalls int
	pullCalls  int
}

func (s *bulkLockContentionService) ResolveSyncSelection(_ context.Context, _ string, selected service.SyncSelection) (service.SyncSelection, error) {
	return service.SelectSyncCollections([]service.RepositoryScope{service.RepositoryScopeIssues, service.RepositoryScopeWiki}, selected)
}

func (s *bulkLockContentionService) BulkSyncIssues(context.Context, service.BulkSyncRequest) (*service.SyncResourcesResult, error) {
	s.issueCalls++
	return nil, s.err
}

func (s *bulkLockContentionService) BulkSyncPullRequests(context.Context, service.BulkSyncRequest) (*service.SyncResourcesResult, error) {
	s.pullCalls++
	return &service.SyncResourcesResult{}, nil
}

func populatedStore(t *testing.T) cache.Store {
	t.Helper()
	store, err := cache.NewInMemorySQLiteStore(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	if err := store.AddRepository(context.Background(), cache.RepositoryBinding{RepoID: "fixture-a", Owner: "owner-a", Name: "repo-a", APIBaseURL: "https://example.invalid/api", Scopes: []cache.RepositoryScope{cache.RepositoryScopeIssues, cache.RepositoryScopeWiki}}); err != nil {
		t.Fatal(err)
	}
	graphs := []cache.SourceGraph{
		{
			Source:     cache.Source{RepoID: "fixture-a", ID: "DOC-123", Kind: "doc", Path: "docs/backlog.md", Title: "Backlog", Body: "backlog overview\nready task details\nmore context", Status: "active", Labels: []string{"knowledge"}, ContentHash: "h1", CreatedAt: now, UpdatedAt: now},
			SyncStatus: &cache.SyncStatus{RepoID: "fixture-a", SourceID: "DOC-123", RemoteType: "issue", RemoteID: "100", RemoteRevision: "r1", Status: "fresh", LastFetchedAt: now},
			Chunks:     []cache.Chunk{{RepoID: "fixture-a", ID: "chunk-doc-123", SourceID: "DOC-123", RecordID: "DOC-123", ContentHash: "h1", ByteStart: 0, ByteEnd: 16, LineStart: 1, LineEnd: 1, Text: "backlog overview", NormalizedText: "backlog overview"}},
		},
		{
			Source:     cache.Source{RepoID: "fixture-a", ID: "ISSUE-42", Kind: "issue", Path: "issues/42.md", Title: "Live-shaped issue", Body: "parity issue body for connected client reads", Status: "open", ContentHash: "h-issue-42", CreatedAt: now.Add(time.Minute), UpdatedAt: now.Add(time.Minute)},
			SyncStatus: &cache.SyncStatus{RepoID: "fixture-a", SourceID: "ISSUE-42", RemoteType: "issue", RemoteID: "42", RemoteRevision: "issue-r42", Status: "fresh", LastFetchedAt: now.Add(time.Minute)},
			Identities: []cache.Identity{{RepoID: "fixture-a", AliasType: "issue", Alias: "42", Remote: cache.RemoteAlias{Type: "issue", ID: "42"}}},
			Chunks:     []cache.Chunk{{RepoID: "fixture-a", ID: "chunk-issue-42", SourceID: "ISSUE-42", RecordID: "ISSUE-42", ContentHash: "h-issue-42", ByteStart: 0, ByteEnd: 18, LineStart: 1, LineEnd: 1, Text: "parity issue body", NormalizedText: "parity issue body"}},
		},
		{
			Source:     cache.Source{RepoID: "fixture-a", ID: "WIKI-7", Kind: "wiki", Path: "wiki/live-readiness.md", Title: "Live Readiness Wiki", Body: "parity wiki body for connected client reads", Status: "published", ContentHash: "h-wiki-7", CreatedAt: now.Add(2 * time.Minute), UpdatedAt: now.Add(2 * time.Minute)},
			SyncStatus: &cache.SyncStatus{RepoID: "fixture-a", SourceID: "WIKI-7", RemoteType: "wiki", RemoteID: "7", RemoteRevision: "wiki-r7", Status: "fresh", LastFetchedAt: now.Add(2 * time.Minute)},
			Identities: []cache.Identity{{RepoID: "fixture-a", AliasType: "wiki", Alias: "7", Remote: cache.RemoteAlias{Type: "wiki", ID: "7"}}},
			Chunks:     []cache.Chunk{{RepoID: "fixture-a", ID: "chunk-wiki-7", SourceID: "WIKI-7", RecordID: "WIKI-7", ContentHash: "h-wiki-7", ByteStart: 0, ByteEnd: 17, LineStart: 1, LineEnd: 1, Text: "parity wiki body", NormalizedText: "parity wiki body"}},
		},
		{
			Source: cache.Source{RepoID: "fixture-a", ID: "TASK-1", Kind: "task", Path: "project/tasks/task-1.md", Title: "Ready Task", Body: "task references DOC-123", Status: "ready", ContentHash: "h2", CreatedAt: now.Add(3 * time.Minute), UpdatedAt: now.Add(3 * time.Minute)},
			Links:  []cache.Link{{RepoID: "fixture-a", SourceID: "TASK-1", TargetID: "DOC-123", Kind: "mentions", Text: "see DOC-123"}},
		},
	}
	for _, graph := range graphs {
		if err := store.UpsertSourceGraph(context.Background(), graph); err != nil {
			t.Fatal(err)
		}
	}
	for _, event := range []cache.SyncEvent{
		{RepoID: "fixture-a", ID: "sync-doc-123", SourceID: "DOC-123", RemoteType: "issue", RemoteID: "100", RemoteRevision: "r1", Status: "succeeded", IdempotencyKey: "sync-doc-123", CreatedAt: now, StartedAt: now, CompletedAt: now},
		{RepoID: "fixture-a", ID: "sync-issue-42", SourceID: "ISSUE-42", RemoteType: "issue", RemoteID: "42", RemoteRevision: "issue-r42", Status: "succeeded", IdempotencyKey: "sync-issue-42", CreatedAt: now.Add(time.Minute), StartedAt: now.Add(time.Minute), CompletedAt: now.Add(time.Minute)},
		{RepoID: "fixture-a", ID: "sync-wiki-7", SourceID: "WIKI-7", RemoteType: "wiki", RemoteID: "7", RemoteRevision: "wiki-r7", Status: "succeeded", IdempotencyKey: "sync-wiki-7", CreatedAt: now.Add(2 * time.Minute), StartedAt: now.Add(2 * time.Minute), CompletedAt: now.Add(2 * time.Minute)},
	} {
		if err := store.RecordSyncEvent(context.Background(), event); err != nil {
			t.Fatal(err)
		}
	}
	return store
}
