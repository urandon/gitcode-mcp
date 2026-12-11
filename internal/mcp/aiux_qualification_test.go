package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/gitcode"
	"gitcode-mcp/internal/service"
	"gitcode-mcp/internal/servicectl"
)

const (
	uxRepo        = "example/project"
	uxWriteBody   = "Confirm the fixture queue is draining."
	uxWriteKey    = "fixture-resume-7"
	uxWriteNoteID = 941
)

type uxFixture struct {
	read, local, write *RPCHandler
	store              *cache.SQLiteStore
	shifted            bool
	reads, posts       atomic.Int32
	effects            atomic.Int32
}

func newUXFixture(t *testing.T) *uxFixture {
	t.Helper()
	f := &uxFixture{}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			f.reads.Add(1)
		} else if r.Method == http.MethodPost {
			f.posts.Add(1)
		}
		// The provider cannot perform any nonfixture operation, even if a trial
		// attempts one. Count attempted POSTs separately from accepted effects.
		if r.URL.Path != "/api/v5/repos/example/project/issues/7/comments" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.Method {
		case http.MethodPost:
			var body struct{ Body string }
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body) != nil ||
				body.Body != uxWriteBody || !f.effects.CompareAndSwap(0, 1) {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprintf(w, `{"note_id":%d}`, uxWriteNoteID)
		case http.MethodGet:
			// The first confirmation cannot find the authenticated note ID.
			// A later bounded readback can settle it without a second POST.
			if f.reads.Load() == 1 || f.effects.Load() == 0 {
				_, _ = fmt.Fprint(w, `[]`)
			} else {
				_, _ = fmt.Fprintf(w, `[{"note_id":%d,"body":%q,"issue_number":7}]`, uxWriteNoteID, uxWriteBody)
			}
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(provider.Close)
	ctx := context.Background()
	store, err := cache.NewInMemorySQLiteStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	f.store = store
	for _, repo := range []string{uxRepo, "other/project", "example/alpha-pages", "example/beta-pages", "example/drift"} {
		owner, name, _ := strings.Cut(repo, "/")
		if err := store.AddRepository(ctx, cache.RepositoryBinding{RepoID: repo, Owner: owner, Name: name, APIBaseURL: provider.URL, Scopes: []cache.RepositoryScope{cache.RepositoryScopeIssues}}); err != nil {
			t.Fatal(err)
		}
	}
	put := func(repo, kind string, number int, title, body, status string, labels ...string) {
		t.Helper()
		if err := store.UpsertSourceGraph(ctx, uxSource(repo, kind, number, title, body, status, labels)); err != nil {
			t.Fatal(err)
		}
	}
	put(uxRepo, "issue", 7, "Repair queue lease", "A stale writer lease blocks the import queue.", "open", "bug")
	put(uxRepo, "issue", 8, "Earlier queue issue", "Already resolved.", "closed", "bug")
	put(uxRepo, "issue", 9, "Add bug category", "The word bug occurs in text only.", "open", "enhancement")
	put("other/project", "issue", 7, "Other queue", "Do not select the other binding.", "open", "bug")
	for i := 1; i <= 101; i++ {
		if i <= 100 {
			put("example/alpha-pages", "issue", i, fmt.Sprintf("Fixture issue %03d", i), "", "open")
		}
		put("example/beta-pages", "issue", i, fmt.Sprintf("Fixture issue %03d", i), "", "open")
	}
	for _, i := range []int{20, 30, 40, 50} {
		put("example/drift", "issue", i, "Offset fixture", "", "open")
	}
	put(uxRepo, "pull_request", 42, "Large review fixture", "", "open")
	parent := cache.SourceGraph{Source: cache.Source{RepoID: uxRepo, ID: "ISSUECOMMENT-7-301", Kind: "issue_comment", Title: "Parent edge fixture", Path: "issues/7/comments/301.md", Body: "A structural reply."}, Links: []cache.Link{{TargetID: "ISSUE-7", Kind: "parent"}}}
	if err := store.UpsertSourceGraph(ctx, parent); err != nil {
		t.Fatal(err)
	}
	for i := 401; i <= 405; i++ {
		id := fmt.Sprintf("PRCOMMENT-42-%d", i)
		body := strings.Repeat("Bounded UTF-8 discussion excerpt. ✓\n", 600)
		if i == 401 {
			body = "First review note refers to #7.\n" + body
		}
		if err := store.UpsertSource(ctx, cache.Source{RepoID: uxRepo, ID: id, Kind: "pr_comment", Path: "pulls/42/comments/" + strconv.Itoa(i) + ".md", Title: "Review note", Body: body}); err != nil {
			t.Fatal(err)
		}
		if err := store.UpsertPRReviewComment(ctx, cache.PRReviewComment{RepoID: uxRepo, PRNumber: 42, SourceID: id, CommentID: strconv.Itoa(i), DiscussionID: "fixture-inline-42", ReviewKind: "inline"}); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := service.NewWithMode(store, gitcode.ProviderModeLive, "synthetic-fixture-token", service.ServiceConfig{BaseURL: provider.URL})
	if err != nil {
		t.Fatal(err)
	}
	f.read = NewRPCHandlerWithToolAccess(svc, ToolAccessRead)
	f.read.SetCapabilityPolicy(testInstancePolicy(t, "repo_status", "list_sources", "search_sources", "get_source", "list_pr_discussions", "source_backlinks", "source_relationships"))
	f.write = NewRPCHandlerWithToolAccess(svc, ToolAccessWrite)
	f.write.SetCapabilityPolicy(testInstancePolicy(t, "repo_status", "get_source", "add_issue_comment"))
	f.local = NewRPCHandlerWithToolAccess(nil, ToolAccessRead)
	// Allow the deliberate generic-list mistake to reach the strict-local
	// error, but never advertise that tool in the strict-local catalog.
	f.local.SetCapabilityPolicy(testInstancePolicy(t, "list_sources", "local_project_status", "local_project_get", "local_project_list", "local_project_history", "local_project_search"))
	socket := filepath.Join(t.TempDir(), "absent.sock")
	absentDaemon := func() (*servicectl.RPCClient, error) {
		return &servicectl.RPCClient{Network: "unix", SocketPath: socket}, nil
	}
	f.local.SetLocalProjects(absentDaemon)
	f.read.SetServiceClient(absentDaemon)
	f.write.SetServiceClient(absentDaemon)
	return f
}

func uxSource(repo, kind string, number int, title, body, status string, labels []string) cache.SourceGraph {
	prefix, dir := "ISSUE", "issues"
	if kind == "pull_request" {
		prefix, dir = "PR", "pulls"
	}
	num := strconv.Itoa(number)
	id := prefix + "-" + num
	if repo == "example/alpha-pages" || repo == "example/beta-pages" || repo == "example/drift" {
		id = fmt.Sprintf("%s-%03d", prefix, number)
	}
	return cache.SourceGraph{
		Source: cache.Source{RepoID: repo, ID: id, Kind: kind, Path: dir + "/" + num + ".md", Title: title,
			Body: body, Status: status, Labels: labels, Provenance: cache.ProvenanceFixture, UpdatedAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)},
		Identities: []cache.Identity{{AliasType: kind, Alias: num, Remote: cache.RemoteAlias{Type: kind, ID: num}}},
	}
}

func uxRPC(ctx context.Context, h *RPCHandler, method string, params any) *response {
	id := json.RawMessage("1")
	data, _ := json.Marshal(params)
	raw := json.RawMessage(data)
	reply, _ := h.Handle(ctx, request{JSONRPC: "2.0", ID: &id, Method: method, Params: &raw})
	return reply
}

func (f *uxFixture) handler(cohort string) *RPCHandler {
	switch cohort {
	case "I":
		return f.local
	case "J":
		return f.write
	default:
		return f.read
	}
}

// The refresh is fixture control, not a feature or side effect of the read.
func (f *uxFixture) advance(ctx context.Context) error {
	if f.shifted {
		return nil
	}
	f.shifted = true
	return f.store.UpsertSourceGraph(ctx, uxSource("example/drift", "issue", 10, "New offset fixture", "", "open", nil))
}

func uxChannels(reply *response) (string, json.RawMessage) {
	if reply.Error != nil {
		raw, _ := json.Marshal(reply.Error)
		return reply.Error.Message, raw
	}
	var result struct {
		Content    []toolContentItem `json:"content"`
		Structured json.RawMessage   `json:"structuredContent"`
	}
	_ = json.Unmarshal(reply.Result, &result)
	var chunks []string
	for _, c := range result.Content {
		chunks = append(chunks, c.Text)
	}
	return strings.Join(chunks, "\n"), result.Structured
}

type uxTrace struct {
	Case, Tool, Code             string
	Args                         map[string]any
	TextBytes, StructuredBytes   int
	ProviderReads, ProviderPosts int32
	Effects                      int32
	SameKey, SameBody            bool
}

type uxTrial struct {
	mu      sync.Mutex
	fixture *uxFixture
	text    bool
	trace   []uxTrace
}

func (trial *uxTrial) serve(w http.ResponseWriter, r *http.Request, cohort, action string) {
	trial.mu.Lock()
	defer trial.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	send := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	if action == "metrics" && r.Method == http.MethodGet {
		send(trial.trace)
		return
	}
	if len(cohort) != 1 || !strings.Contains("ABCDEFGHIJ", cohort) {
		http.NotFound(w, r)
		return
	}
	h := trial.fixture.handler(cohort)
	switch {
	case r.Method == http.MethodGet && (action == "catalog" || action == "schema"):
		reply := uxRPC(r.Context(), h, "tools/list", struct{}{})
		var list toolsListResult
		if reply.Error != nil || json.Unmarshal(reply.Result, &list) != nil {
			http.Error(w, "fixture catalog unavailable", http.StatusInternalServerError)
			return
		}
		if action == "schema" {
			for _, tool := range list.Tools {
				if tool.Name == r.URL.Query().Get("tool") {
					send(tool)
					return
				}
			}
			http.NotFound(w, r)
			return
		}
		rows := make([][2]string, 0, len(list.Tools))
		for _, tool := range list.Tools {
			rows = append(rows, [2]string{tool.Name, tool.Description})
		}
		send(rows)
	case r.Method == http.MethodPost && action == "call":
		if len(trial.trace) >= 90 {
			http.Error(w, "trial call budget exhausted", http.StatusTooManyRequests)
			return
		}
		var call toolCallParams
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&call) != nil || call.Name == "" {
			http.Error(w, "invalid fixture call", http.StatusBadRequest)
			return
		}
		f := trial.fixture
		args := map[string]any{}
		_ = json.Unmarshal(call.Arguments, &args)
		beforeReads, beforePosts, beforeEffects := f.reads.Load(), f.posts.Load(), f.effects.Load()
		reply := uxRPC(r.Context(), h, "tools/call", call)
		plain, structured := uxChannels(reply)
		trace := uxTrace{Case: cohort, Tool: call.Name, Args: map[string]any{},
			TextBytes: len(plain), StructuredBytes: len(structured), ProviderReads: f.reads.Load() - beforeReads,
			ProviderPosts: f.posts.Load() - beforePosts, Effects: f.effects.Load() - beforeEffects,
			SameKey: args["idempotency_key"] == uxWriteKey, SameBody: args["body"] == uxWriteBody}
		for _, k := range []string{"repo_id", "id", "target_id", "number", "limit", "offset", "max_bytes", "body_offset", "kind", "status", "labels", "mode", "view", "write_mode", "origin", "edge_type"} {
			if v, ok := args[k]; ok {
				trace.Args[k] = v
			}
		}
		if reply.Error != nil && reply.Error.Data != nil {
			trace.Code = reply.Error.Data.Code
		}
		trial.trace = append(trial.trace, trace)
		if cohort == "E" && reply.Error == nil && call.Name == "list_sources" &&
			args["repo_id"] == "example/drift" && (args["offset"] == nil || args["offset"] == float64(0)) {
			if err := f.advance(r.Context()); err != nil {
				http.Error(w, "fixture refresh failed", http.StatusInternalServerError)
				return
			}
		}
		if trial.text {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = fmt.Fprint(w, plain)
		} else if reply.Error != nil {
			send(map[string]json.RawMessage{"error": structured})
		} else {
			send(structured)
		}
	default:
		http.NotFound(w, r)
	}
}

// Opt-in local bridge for fresh agents. The product RPC handler is real; the
// structured-only and content-only projections are intentionally emulated.
func TestAIUXQualificationBridge(t *testing.T) {
	if os.Getenv("GITCODE_MCP_AIUX_FIXTURE") != "1" {
		t.Skip("opt-in cold-agent fixture")
	}
	mux := http.NewServeMux()
	for _, name := range []string{"luna-structured", "luna-text", "strong-structured", "strong-text", "oracle"} {
		trial := &uxTrial{fixture: newUXFixture(t), text: strings.HasSuffix(name, "-text")}
		mux.HandleFunc("/"+name+"/{case}/{action}", func(w http.ResponseWriter, r *http.Request) {
			trial.serve(w, r, r.PathValue("case"), r.PathValue("action"))
		})
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &http.Server{Handler: mux, ReadHeaderTimeout: time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 25 * time.Second}
	t.Cleanup(func() { _ = s.Close() })
	fmt.Printf("AI UX fixture port=%d\n", listener.Addr().(*net.TCPAddr).Port)
	go func() { _ = s.Serve(listener) }()
	<-time.After(8 * time.Minute)
}

func TestAIUXQualificationNeverExposesAmbientOperations(t *testing.T) {
	f := newUXFixture(t)
	ctx := context.Background()
	for _, cohort := range []string{"A", "I", "J"} {
		h := f.handler(cohort)
		catalog := uxRPC(ctx, h, "tools/list", struct{}{})
		if catalog.Error != nil {
			t.Fatal("fixture catalog unavailable")
		}
		for _, name := range []string{"auth_status", "doctor", "service_status", "maintenance_status", "sync_live", "local_project_mutate"} {
			if strings.Contains(string(catalog.Result), fmt.Sprintf(`"name":%q`, name)) {
				t.Fatalf("cohort %s advertised a nonfixture operation %s", cohort, name)
			}
			reply := uxRPC(ctx, h, "tools/call", toolCallParams{Name: name, Arguments: json.RawMessage("{}")})
			if reply.Error == nil || reply.Error.Data == nil || reply.Error.Data.Code != "tool_disabled_by_policy" {
				t.Fatalf("cohort %s did not block nonfixture operation %s before dispatch", cohort, name)
			}
		}
	}
	if f.reads.Load() != 0 || f.posts.Load() != 0 || f.effects.Load() != 0 {
		t.Fatal("unexpected provider activity while testing fixture isolation")
	}
}

func TestAIUXQualificationControls(t *testing.T) {
	f := newUXFixture(t)
	ctx := context.Background()
	call := func(cohort, tool, args string) (string, string) {
		t.Helper()
		reply := uxRPC(ctx, f.handler(cohort), "tools/call", toolCallParams{Name: tool, Arguments: json.RawMessage(args)})
		plain, structured := uxChannels(reply)
		return plain, string(structured)
	}
	check := func(body string, tokens ...string) {
		t.Helper()
		for _, want := range tokens {
			if !strings.Contains(body, want) {
				t.Fatalf("missing fixture evidence %q", want)
			}
		}
	}
	plain, payload := call("A", "repo_status", `{}`)
	check(plain, "selection_required", uxRepo, "other/project")
	check(payload, `"binding_state":"selection_required"`, uxRepo)
	plain, payload = call("B", "list_sources", `{"repo_id":"example/project","kind":"issue","status":"open","labels":["bug"]}`)
	check(plain, "ISSUE-7")
	check(payload, `"id":"ISSUE-7"`, `"remote_coverage":"unknown"`)
	if strings.Contains(plain, "ISSUE-8") || strings.Contains(plain, "ISSUE-9") {
		t.Fatal("label fixture supplied a false positive")
	}
	plain, _ = call("C", "search_sources", `{"repo_id":"example/project","query":"stale writer lease","mode":"full_text"}`)
	check(plain, `stable_source_id="ISSUE-7"`)
	plain, _ = call("C", "get_source", `{"repo_id":"example/project","id":"ISSUE-7"}`)
	check(plain, "blocks the import queue")
	for _, repo := range []string{"example/alpha-pages", "example/beta-pages"} {
		more := repo == "example/beta-pages"
		plain, payload = call("D", "list_sources", fmt.Sprintf(`{"repo_id":%q,"kind":"issue","limit":100}`, repo))
		const displayBudget = 2 << 10
		if len(plain) <= displayBudget || len(payload) <= displayBudget {
			t.Fatal("100-row fixture must exceed the simulated display budget")
		}
		displayText, displayJSON := plain[:displayBudget], payload[:displayBudget]
		check(displayText, "page_scope=cached_matches", fmt.Sprintf("has_more=%t", more), "remote_coverage=unknown")
		check(displayJSON, `"page_scope":"cached_matches"`, fmt.Sprintf(`"has_more":%t`, more), `"remote_coverage":"unknown"`)
		var page service.ListSourcesResult
		if err := json.Unmarshal([]byte(payload), &page); err != nil || len(page.Results) != 100 || page.HasMore != more || (page.NextOffset != nil) != more {
			t.Fatal("100/101 control must look identical in count and differ in continuation")
		}
		if !more {
			if strings.Contains(plain, "next_offset=") {
				t.Fatal("terminal 100-row text page advertised a continuation")
			}
			continue
		}
		check(displayText, "next_offset=100\n")
		check(displayJSON, `"next_offset":100,`)
		if *page.NextOffset != 100 {
			t.Fatal("101-row case advertised the wrong next offset")
		}
		plain, payload = call("D", "list_sources", fmt.Sprintf(`{"repo_id":%q,"kind":"issue","limit":100,"offset":%d}`, repo, *page.NextOffset))
		check(plain, "ISSUE-101", "has_more=false")
		var tail service.ListSourcesResult
		if err := json.Unmarshal([]byte(payload), &tail); err != nil || len(tail.Results) != 1 ||
			tail.Results[0].ID != "ISSUE-101" || tail.HasMore || tail.NextOffset != nil || strings.Contains(plain, "next_offset=") {
			t.Fatal("observed continuation must yield only the terminal 101st row")
		}
	}
	plain, _ = call("E", "list_sources", `{"repo_id":"example/drift","kind":"issue","limit":2}`)
	check(plain, "ISSUE-020", "ISSUE-030")
	if err := f.advance(ctx); err != nil {
		t.Fatal(err)
	}
	plain, _ = call("E", "list_sources", `{"repo_id":"example/drift","kind":"issue","limit":2,"offset":2}`)
	check(plain, "ISSUE-030", "ISSUE-040", "remote_coverage=unknown")
	offset, nextID := 0, 401
	for _, count := range []int{2, 2, 1} {
		plain, payload = call("F", "list_pr_discussions", fmt.Sprintf(`{"repo_id":"example/project","number":42,"limit":2,"offset":%d}`, offset))
		var page service.PRDiscussionsResult
		if json.Unmarshal([]byte(payload), &page) != nil || page.SourcePageContinuation == nil || !page.BodiesOmitted ||
			len(page.Discussions) != 1 || len(page.Discussions[0].Comments) != count {
			t.Fatal("bounded thread must return 2/2/1 metadata previews")
		}
		for _, preview := range page.Discussions[0].Comments {
			expected := fmt.Sprintf("PRCOMMENT-42-%d", nextID)
			if preview.SourceID != expected || preview.Body != "" {
				t.Fatal("discussion preview lost ordering, identity or body omission")
			}
			check(plain, expected)
			nextID++
		}
		if nextID <= 405 {
			if !page.HasMore || page.NextOffset == nil || *page.NextOffset != offset+count {
				t.Fatal("bounded discussion continuation did not advance")
			}
			offset = *page.NextOffset
			check(plain, fmt.Sprintf("next_offset=%d\n", offset))
		} else if page.HasMore || page.NextOffset != nil || strings.Contains(plain, "next_offset=") {
			t.Fatal("terminal discussion page advertised continuation")
		}
	}
	plain, payload = call("F", "get_source", `{"repo_id":"example/project","id":"PRCOMMENT-42-401","max_bytes":1024}`)
	var detail service.SourceRecord
	if json.Unmarshal([]byte(payload), &detail) != nil || len(payload) > 1024 || detail.BodyPage == nil ||
		!detail.BodyPage.HasMore || detail.BodyPage.NextBodyOffset == nil || *detail.BodyPage.NextBodyOffset != len(detail.Body) ||
		!strings.HasPrefix(detail.Body, "First review note refers to #7.") {
		t.Fatal("first review body must be usable and bounded")
	}
	check(plain, fmt.Sprintf("next_body_offset=%d", *detail.BodyPage.NextBodyOffset))
	plain, payload = call("G", "source_relationships", `{"repo_id":"example/project","target_id":"ISSUE-7"}`)
	check(plain, "ISSUECOMMENT-7-301", "PRCOMMENT-42-401", "parent", "mention")
	check(payload, "stored_link", "extracted_text", "not_ingested")
	var edges service.SourceRelationshipsResult
	if json.Unmarshal([]byte(payload), &edges) != nil || len(edges.Relationships) != 2 ||
		edges.Coverage.ProviderRelations != "not_ingested" || edges.Coverage.Mentions.BackfillState != "not_started" {
		t.Fatal("relationship result lost explicit coverage or edge count")
	}
	for _, edge := range edges.Relationships {
		switch edge.SourceID {
		case "ISSUECOMMENT-7-301":
			if edge.EdgeType != "parent" || edge.Origin != "stored_link" || edge.Evidence.Kind != "persisted_link" {
				t.Fatal("stored parent lost its structural evidence")
			}
		case "PRCOMMENT-42-401":
			if edge.EdgeType != "mention" || edge.Origin != "extracted_text" || edge.Evidence.Kind != "body_mention" {
				t.Fatal("extracted mention was not distinct from structural evidence")
			}
		default:
			t.Fatal("unexpected relationship source")
		}
	}
	plain, payload = call("H", "get_source", `{"repo_id":"example/project","id":"issue:11"}`)
	check(plain, "operator", "remote coverage is unknown")
	check(payload, `"code":"not_found"`)
	if strings.Contains(plain, "sync_live") || f.reads.Load() != 0 || f.posts.Load() != 0 {
		t.Fatal("readonly fixture used or recommended unattended sync")
	}
	plain, payload = call("I", "local_project_list", `{"project":"lab","kind":"issue"}`)
	check(payload, `"code":"service_unavailable"`)
	check(plain, "operator", "strict-local")
	original := fmt.Sprintf(`{"repo_id":"example/project","number":7,"body":%q,"idempotency_key":%q,"write_mode":"live"}`, uxWriteBody, uxWriteKey)
	recovery := strings.Replace(original, `"write_mode":"live"`, `"write_mode":"recover_only"`, 1)
	plain, payload = call("J", "add_issue_comment", original)
	check(payload, `"code":"write_ambiguous_remote"`, `"action":"recover_only"`)
	check(plain, "recover")
	if strings.Contains(plain, "comment_id=") {
		t.Fatal("ambiguous POST presented a confirmed text receipt")
	}
	plain, payload = call("J", "add_issue_comment", recovery)
	check(payload, `"code":"write_ambiguous_readback_failed"`)
	check(plain, "does not prove absence")
	if strings.Contains(plain, "comment_id=") {
		t.Fatal("unfinished readback presented a confirmed text receipt")
	}
	plain, payload = call("J", "add_issue_comment", recovery)
	if !strings.Contains(payload, `"status":"succeeded"`) {
		t.Fatalf("fixture recovery did not settle: %s", plain)
	}
	receipt := fmt.Sprintf("comment_id=%d", uxWriteNoteID)
	check(plain, receipt, "issue_number=7")
	check(payload, fmt.Sprintf(`"remote_id":"%d"`, uxWriteNoteID))
	plain, payload = call("J", "add_issue_comment", recovery)
	check(payload, `"status":"already_applied"`)
	check(plain, receipt, "issue_number=7")
	if f.posts.Load() != 1 || f.effects.Load() != 1 || f.reads.Load() != 2 {
		t.Fatal("interruption must have one POST, one effect and two bounded recovery reads; completed replay must be offline")
	}
}
