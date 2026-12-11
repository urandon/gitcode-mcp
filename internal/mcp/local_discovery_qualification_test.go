package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gitcode-mcp/internal/localgit"
	"gitcode-mcp/internal/service"
	"gitcode-mcp/internal/servicectl"
)

// localDiscoveryEndpoints uses the real local MCP client/framing with an
// isolated Unix socket peer. It never uses the operator's daemon or config.
func localDiscoveryEndpoints(t *testing.T) (ready, unavailable *RPCHandler) {
	t.Helper()
	dir, err := os.MkdirTemp("", "mcp-local-")
	if err != nil {
		t.Fatal("cannot allocate isolated fixture directory")
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "peer.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal("cannot listen on fixture socket")
	}
	serve := func(conn net.Conn) {
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(time.Second))
		var req servicectl.RPCRequest
		if err := json.NewDecoder(conn).Decode(&req); err != nil {
			return
		}
		resp := servicectl.RPCResponse{JSONRPC: "2.0", ID: req.ID}
		switch req.Method {
		case "LocalProjects.Status":
			resp.Result = service.LocalProjectsStatus{Projects: []service.LocalProjectStatus{
				{Project: "lab", ProjectID: "fixture-lab", Readable: true, ReadOnly: true, State: "read_only", Commit: strings.Repeat("a", 40)},
			}}
		case "LocalProjects.List":
			var q service.LocalProjectQuery
			switch {
			case json.Unmarshal(req.Params, &q) != nil:
				resp.Error = &servicectl.RPCError{Code: -32000, Message: "invalid fixture selector", DiagnosticCode: "local_git_invalid_argument"}
			case q.Project != "lab":
				resp.Error = &servicectl.RPCError{Code: -32000, Message: "project not registered in fixture", DiagnosticCode: "local_git_unknown_project"}
			default:
				resp.Result = fixtureLocalListPage(q)
			}
		default:
			resp.Error = &servicectl.RPCError{Code: -32000, Message: "operation outside fixture", DiagnosticCode: "local_git_unsupported_capability"}
		}
		_ = json.NewEncoder(conn).Encode(resp)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			serve(conn)
		}
	}()
	t.Cleanup(func() { _ = listener.Close(); <-done })
	handler := func(path string) *RPCHandler {
		h := NewRPCHandlerWithToolAccess(nil, ToolAccessRead)
		h.SetLocalProjects(func() (*servicectl.RPCClient, error) {
			return &servicectl.RPCClient{Network: "unix", SocketPath: path}, nil
		})
		return h
	}
	return handler(socket), handler(filepath.Join(dir, "absent.sock"))
}

func fixtureLocalListPage(q service.LocalProjectQuery) []localgit.Entity {
	makeEntity := func(id, state, title, parent, path string) localgit.Entity {
		return localgit.Entity{
			Metadata: localgit.Metadata{Schema: localgit.SchemaVersion, ID: id, Kind: q.Kind, State: state, Title: title, ParentID: parent},
			Body:     "fixture body only in structuredContent",
			Citation: localgit.Citation{ProjectID: "fixture-lab", Kind: q.Kind,
				ID: id, Commit: strings.Repeat("a", 40), Blob: strings.Repeat("b", 40), Path: path},
		}
	}
	rows := []localgit.Entity{}
	switch q.Kind {
	case localgit.Issue:
		if q.Status == "" || q.Status == "open" {
			rows = append(rows, makeEntity("ISSUE-1", "open", "Calibrate fixture queue", "", "issues/ISSUE-1/issue.md"))
		}
	case localgit.Comment:
		rows = append(rows, makeEntity("COMMENT-1", "active", "Check the queue", "ISSUE-1", "issues/ISSUE-1/comments/COMMENT-1.md"))
	case localgit.Wiki:
		rows = append(rows,
			makeEntity("DOC-1", "active", "State \"table\"\t✓", "", "wiki/DOC-1.md"),
			makeEntity("DOC-2", "active", "Operator notes", "", "wiki/DOC-2.md"))
	}
	start := min(q.Offset, len(rows))
	return rows[start:min(start+q.Limit, len(rows))]
}

func TestStrictLocalDiscoveryControls(t *testing.T) {
	ready, down := localDiscoveryEndpoints(t)
	ctx := context.Background()
	const list = "local_project_list"
	const args = `{"project":"lab","kind":"issue"}`
	call := func(h *RPCHandler, tool, args string) *response {
		return uxRPC(ctx, h, "tools/call", toolCallParams{Name: tool, Arguments: json.RawMessage(args)})
	}
	if got := call(ready, list, args); got.Error != nil || !strings.Contains(string(got.Result), `"id":"ISSUE-1"`) {
		t.Fatal("configured fixture daemon does not return the registered project's issue")
	}
	noIPC := func() *RPCHandler {
		h := NewRPCHandlerWithToolAccess(nil, ToolAccessRead)
		h.SetLocalProjects(func() (*servicectl.RPCClient, error) { panic("wrong-route or denied call contacted IPC") })
		return h
	}
	denied := noIPC()
	denied.SetCapabilityPolicy(testInstancePolicy(t, "list_sources", "local_project_status"))
	assertHint := func(t *testing.T, got *response, wantList bool) {
		t.Helper()
		for _, text := range []string{got.Error.Message, got.Error.Data.Remediation} {
			if wantList {
				if !strings.Contains(text, list) || !strings.Contains(text, "project") || !strings.Contains(text, "kind") {
					t.Fatal("wrong-route guidance did not name the allowed tool and selectors")
				}
			} else if strings.Contains(text, list) {
				t.Fatal("wrong-route guidance exposed a forbidden alternative")
			}
			if strings.Contains(text, "service run") || strings.Contains(text, "start the local daemon") {
				t.Fatal("wrong-route guidance suggested starting the daemon")
			}
		}
	}
	for _, tt := range []struct {
		name, tool, args, code string
		h                      *RPCHandler
	}{
		{"generic-with-list-enabled", "list_sources", `{"repo_id":"lab"}`, "local_git_unsupported_capability", noIPC()},
		{"generic-with-list-denied", "list_sources", `{"repo_id":"lab"}`, "local_git_unsupported_capability", denied},
		{"missing-project", list, `{"project":"missing","kind":"issue"}`, "local_git_unknown_project", ready},
		{"unavailable-daemon", list, args, "service_unavailable", down},
		{"policy-denied", list, args, "tool_disabled_by_policy", denied},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := call(tt.h, tt.tool, tt.args)
			if got.Error == nil || got.Error.Data == nil || got.Error.Data.Code != tt.code {
				t.Fatalf("expected typed result %s", tt.code)
			}
			switch tt.name {
			case "generic-with-list-enabled", "generic-with-list-denied":
				assertHint(t, got, tt.name == "generic-with-list-enabled")
			case "missing-project":
				if !strings.Contains(got.Error.Message, "does not know this project selector") {
					t.Fatal("unknown binding was not distinguished from daemon availability")
				}
			case "unavailable-daemon":
				if !strings.Contains(got.Error.Message, "endpoint did not answer") {
					t.Fatal("missing daemon did not report endpoint failure")
				}
			}
		})
	}
}

// The strict-local catalog is the unmodified read-only product catalog, not
// the narrower per-instance case-I grants from the original audit fixture.
func TestAIUXStrictLocalDiscoveryBridge(t *testing.T) {
	if os.Getenv("GITCODE_MCP_AIUX_LOCAL_DISCOVERY") != "1" {
		t.Skip("opt-in cold-agent fixture")
	}
	mux := http.NewServeMux()
	for _, lane := range []string{"luna-text", "luna-structured", "strong-text", "strong-structured"} {
		ready, down := localDiscoveryEndpoints(t)
		if strings.HasSuffix(lane, "-text") {
			ready, down = down, ready // Alternate the daemon state order.
		}
		cacheFixture := newUXFixture(t)
		type route struct {
			name, cohort string
			fixture      *uxFixture
		}
		for _, route := range []route{{"cache", "B", cacheFixture}, {"first", "I", &uxFixture{local: ready}}, {"second", "I", &uxFixture{local: down}}} {
			trial := &uxTrial{fixture: route.fixture, text: strings.HasSuffix(lane, "-text")}
			mux.HandleFunc("/"+lane+"/"+route.name+"/{action}", func(w http.ResponseWriter, r *http.Request) {
				trial.serve(w, r, route.cohort, r.PathValue("action"))
			})
		}
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal("cannot listen on loopback")
	}
	server := &http.Server{Handler: mux, ReadHeaderTimeout: time.Second, ReadTimeout: 4 * time.Second, WriteTimeout: 6 * time.Second}
	t.Cleanup(func() { _ = server.Close() })
	fmt.Printf("AI UX strict-local fixture port=%d\n", listener.Addr().(*net.TCPAddr).Port)
	go func() { _ = server.Serve(listener) }()
	<-time.After(8 * time.Minute)
}
