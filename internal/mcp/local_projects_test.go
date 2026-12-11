package mcp

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"gitcode-mcp/internal/service"
	"gitcode-mcp/internal/servicectl"
)

func TestLocalProjectListTextProjection(t *testing.T) {
	ready, down := localDiscoveryEndpoints(t)
	for _, tt := range []struct {
		name, args, header string
		rows               []string
	}{
		{"issue", `{"project":"lab","kind":"issue"}`, `project="lab" kind=issue offset=0 limit=20 count=1`,
			[]string{`id=ISSUE-1 title="Calibrate fixture queue"`}},
		{"comment", `{"project":"lab","kind":"comment","limit":1}`, `project="lab" kind=comment offset=0 limit=1 count=1`,
			[]string{`id=COMMENT-1 title="Check the queue"`}},
		{"wiki", `{"project":"lab","kind":"wiki","limit":2}`, `project="lab" kind=wiki offset=0 limit=2 count=2`,
			[]string{`id=DOC-1 title="State \"table\"\t✓"`, `id=DOC-2 title="Operator notes"`}},
		{"filtered-empty", `{"project":"lab","kind":"issue","status":"closed"}`,
			`project="lab" kind=issue offset=0 limit=20 count=0`, nil},
		{"offset-empty", `{"project":"lab","kind":"issue","offset":1}`,
			`project="lab" kind=issue offset=1 limit=20 count=0`, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := mcpObservationCall(t, ready, "local_project_list", tt.args)
			if got.Error != nil {
				t.Fatal("fixture list read failed")
			}
			plain, structured := uxChannels(got)
			first, rest, _ := strings.Cut(plain, "\n")
			if !strings.HasSuffix(first, tt.header) {
				t.Errorf("missing page summary before rows: %q", first)
			}
			wantRows := strings.Join(tt.rows, "\n") + "\n"
			if len(tt.rows) == 0 {
				wantRows = "No matching entities on this page.\n"
			}
			if rest != wantRows {
				t.Errorf("incorrect text projection: %q", rest)
			}
			var q service.LocalProjectQuery
			if err := json.Unmarshal([]byte(tt.args), &q); err != nil {
				t.Fatal(err)
			}
			if q.Limit == 0 {
				q.Limit = 20
			}
			want, err := json.Marshal(fixtureLocalListPage(q))
			if err != nil || string(want) != string(structured) {
				t.Fatal("text projection changed the structured array or citation evidence")
			}
		})
	}
	got := mcpObservationCall(t, down, "local_project_list", `{"project":"lab","kind":"issue"}`)
	if got.Error == nil || got.Error.Data == nil || got.Error.Data.Code != "service_unavailable" || len(got.Result) != 0 {
		t.Fatal("unavailable daemon was incorrectly rendered as a successful empty list")
	}
}

func TestLocalProjectDiscoveryPolicyAndClosedArgumentsBeforeIPC(t *testing.T) {
	for _, access := range []ToolAccess{ToolAccessRead, ToolAccessWrite} {
		h := NewRPCHandlerWithToolAccess(nil, access)
		h.SetToolBootstrap(func(context.Context, string, json.RawMessage) (*RPCHandler, error) {
			panic("local tool bootstrapped remote dependencies")
		})
		h.SetLocalProjects(func() (*servicectl.RPCClient, error) { panic("invalid/local discovery entered IPC") })
		id := json.RawMessage(`1`)
		resp, ok := h.Handle(context.Background(), request{JSONRPC: "2.0", ID: &id, Method: "tools/list"})
		if !ok || resp.Error != nil {
			t.Fatal("local discovery failed")
		}
		var list toolsListResult
		if json.Unmarshal(resp.Result, &list) != nil {
			t.Fatal("invalid local tool list")
		}
		want := 5
		if access == ToolAccessWrite {
			want = 7
		}
		if len(list.Tools) != want {
			t.Fatal("local discovery exposed remote or hid required tools")
		}
		names := map[string]bool{}
		for _, tool := range list.Tools {
			if names[tool.Name] {
				t.Fatal("duplicate local tool")
			}
			names[tool.Name] = true
			if !strings.HasPrefix(tool.Name, "local_project_") || tool.InputSchema.AdditionalProperties == nil || *tool.InputSchema.AdditionalProperties {
				t.Fatal("nonlocal or open schema in local discovery")
			}
		}
		for _, name := range []string{"local_project_status", "local_project_get", "local_project_list", "local_project_history", "local_project_search"} {
			if !names[name] {
				t.Fatal("required local read tool missing")
			}
		}
		if names["local_project_mutate"] != (access == ToolAccessWrite) {
			t.Fatal("local mutation discovery policy changed")
		}
		if names["local_project_index"] != (access == ToolAccessWrite) {
			t.Fatal("local derived-index write policy changed")
		}
		for _, test := range []struct{ name, args, code string }{
			{"local_project_get", `{"project":"lab","kind":"issue","id":"ISSUE-1","path":"private-coordinate"}`, "local_git_invalid_argument"},
			{"local_project_get", `{"project":"lab","project":"other","kind":"issue","id":"ISSUE-1"}`, "local_git_invalid_argument"},
			{"local_project_get", `{"project":"lab","kind":"issue","id":"ISSUE-1","max_commits":1}`, "local_git_invalid_argument"},
			{"local_project_get", `{"project":null,"kind":"issue","id":"ISSUE-1"}`, "local_git_invalid_argument"},
			{"local_project_get", `{"kind":"issue","id":"ISSUE-1"}`, "local_git_invalid_argument"},
			{"local_project_list", `{"project":"lab","kind":"issue","limit":129}`, "local_git_invalid_argument"},
			{"local_project_mutate", `{"project":"lab","mutation":{"operation":"create_issue","write_mode":"live","idempotency_key":"key"}}`, "local_git_invalid_argument"},
			{"local_project_mutate", `{"project":"lab","mutation":{"operation":"create_issue","write_mode":"local","idempotency_key":"key","body":"` + string([]byte{0xff}) + `"}}`, "local_git_invalid_argument"},
			{"create_issue", `{}`, "local_git_unsupported_capability"},
			{"local_project_search", `{"project":"lab","query":"x","mode":"semantic"}`, "local_git_invalid_argument"},
			{"local_project_search", `{"project":"lab","query":"x","limit":33}`, "local_git_invalid_argument"},
			{"local_project_search", `{"project":"lab","query":"x","endpoint":"private-coordinate"}`, "local_git_invalid_argument"},
			{"local_project_index", `{"project":"lab","write_mode":"live"}`, "local_git_invalid_argument"},
			{"local_project_index", `{"project":"lab","write_mode":"local","max_chunks":129}`, "local_git_invalid_argument"},
		} {
			if access == ToolAccessRead && (test.name == "local_project_mutate" || test.name == "local_project_index") {
				test.code = "tool_disabled_by_policy"
			}
			resp := mcpObservationCall(t, h, test.name, test.args)
			if resp.Error == nil || resp.Error.Data.Code != test.code {
				t.Fatal("local boundary did not reject before IPC")
			}
			encoded, _ := json.Marshal(resp)
			if strings.Contains(string(encoded), "private-coordinate") {
				t.Fatal("local error reflected input")
			}
		}
	}
}

func TestLocalProjectStdioDiscoveryWithNoDaemon(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n"
	s := NewWithToolAccess(strings.NewReader(input), io.Discard, io.Discard, nil, nil, ToolAccessRead)
	s.SetLocalProjects(func() (*servicectl.RPCClient, error) { panic("discovery connected to daemon") })
	if s.Serve() != nil {
		t.Fatal("local stdio discovery failed")
	}
}

func TestLocalProjectStdioFrameBoundDoesNotEnterIPC(t *testing.T) {
	s := NewWithToolAccess(strings.NewReader(strings.Repeat("x", (1<<20)+1)+"\n"), io.Discard, io.Discard, nil, nil, ToolAccessWrite)
	s.SetLocalProjects(func() (*servicectl.RPCClient, error) { panic("oversized frame entered IPC") })
	if s.Serve() == nil {
		t.Fatal("oversized local frame not bounded")
	}
}
