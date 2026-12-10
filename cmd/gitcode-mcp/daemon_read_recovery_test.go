package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/config"
	"gitcode-mcp/internal/servicectl"
)

type readRecoveryWire struct {
	Error *struct {
		Message string `json:"message"`
		Data    struct {
			Code        string `json:"code"`
			Operation   string `json:"operation"`
			Remediation string `json:"remediation"`
		} `json:"data"`
	} `json:"error"`
}

func TestRepositoryDocsMCPReadsDoNotBootstrapCache(t *testing.T) {
	src := newTestSource(t)
	src.env["GITCODE_MCP_SERVICE_ADDRESS"] = filepath.Join(t.TempDir(), "synthetic-private.sock")
	unusableCache := t.TempDir()
	missingCache := filepath.Join(t.TempDir(), "not-created.db")
	for _, tool := range []string{"repository_docs_search", "repository_docs_status", "repository_docs_policy", "repository_docs_sources", "repository_docs_plan"} {
		t.Run(tool, func(t *testing.T) {
			args := map[string]any{"repo_id": "example/repo", "query": "fixture"}
			for _, path := range []string{unusableCache, missingCache} {
				resp := callReadRecoveryMCP(t, src, tool, args, "--cache-path", path)
				if resp.Error.Data.Code != "service_unavailable" {
					t.Fatalf("cache bootstrap masked missing daemon: %s", resp.Error.Data.Code)
				}
			}
			if tool != "repository_docs_sources" {
				args["registration_id"] = "incomplete"
				resp := callReadRecoveryMCP(t, src, tool, args, "--cache-path", unusableCache)
				if resp.Error.Data.Code != "repository_docs_source_selector_required" {
					t.Fatalf("cache bootstrap masked invalid selector: %s", resp.Error.Data.Code)
				}
			}
		})
	}
	if _, err := os.Stat(missingCache); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("documentation reads created the missing cache")
	}
}

func TestRepositoryDocsMCPExplicitAuthorityFailsClosedOnOlderDaemon(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal("cannot start legacy IPC fixture")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(time.Second))
			var request servicectl.RPCRequest
			if json.NewDecoder(conn).Decode(&request) == nil {
				reply := servicectl.RPCResponse{JSONRPC: "2.0", ID: request.ID}
				if strings.HasPrefix(request.Method, "RepositoryDocs.Bound") {
					reply.Error = &servicectl.RPCError{Code: -32000, Message: "unknown method: " + request.Method}
				} else {
					// Legacy methods would return a valid result for the alias
					// in the wrong cache. Never fall back to such a method.
					reply.Result = map[string]string{"repo_id": "example/wrong-repo"}
				}
				_ = json.NewEncoder(conn).Encode(reply)
			}
			_ = conn.Close()
		}
	}()
	defer func() {
		_ = listener.Close()
		<-done
	}()
	src := newTestSource(t)
	src.env["GITCODE_MCP_SERVICE_NETWORK"] = "tcp"
	src.env["GITCODE_MCP_SERVICE_ADDRESS"] = listener.Addr().String()
	for _, tool := range []string{"repository_docs_search", "repository_docs_status", "repository_docs_policy"} {
		resp := callReadRecoveryMCP(t, src, tool, map[string]any{
			"repo_id": "fixture-app", "registration_id": "reg-1", "source_registration_id": "source-1",
			"source_registration_generation": 1, "query": "fixture",
		}, "--cache-path", filepath.Join(t.TempDir(), "cache.db"))
		if resp.Error.Data.Code != "repository_docs_protocol_upgrade_required" || resp.Error.Data.Operation != tool ||
			!strings.Contains(resp.Error.Message, "restart") || strings.Contains(resp.Error.Message, "service start") {
			t.Fatalf("older daemon did not return a typed version handoff for %s", tool)
		}
	}
}

func callReadRecoveryMCP(t *testing.T, src config.Source, name string, params any, args ...string) readRecoveryWire {
	t.Helper()
	input, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": projectTool(name, params)})
	var out, stderr bytes.Buffer
	if run(append([]string{"--mcp"}, args...), strings.NewReader(string(input)+"\n"), &out, &stderr, src) != 0 {
		t.Fatal("MCP read entrypoint failed")
	}
	var result readRecoveryWire
	if json.Unmarshal(out.Bytes(), &result) != nil || result.Error == nil {
		t.Fatal("missing MCP error frame")
	}
	if strings.Contains(out.String()+stderr.String(), "synthetic-private") {
		t.Fatal("daemon diagnostic exposed a private socket component")
	}
	return result
}

func TestRepositoryDocsAbsentDaemonReadRecovery(t *testing.T) {
	src := newTestSource(t)
	src.env["GITCODE_MCP_SERVICE_ADDRESS"] = filepath.Join(t.TempDir(), "synthetic-private.sock")
	cachePath := filepath.Join(t.TempDir(), "cache.db")
	ctx := context.Background()
	store, err := cache.NewSQLiteStore(ctx, cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddRepository(ctx, cache.RepositoryBinding{RepoID: "example/repo", Owner: "example", Name: "repo"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"repository_docs_search", "repository_docs_sources", "repository_docs_status", "repository_docs_policy", "repository_docs_plan"} {
		t.Run(tool, func(t *testing.T) {
			args := map[string]any{"repo_id": "example/repo"}
			if tool == "repository_docs_search" {
				args["query"] = "fixture"
			}
			resp := callReadRecoveryMCP(t, src, tool, args, "--cache-path", cachePath)
			if resp.Error.Data.Code != "service_unavailable" || resp.Error.Data.Operation != tool || !strings.Contains(resp.Error.Message, "gitcode-mcp service status") || !strings.Contains(resp.Error.Data.Remediation, "gitcode-mcp service start") {
				t.Fatalf("unexpected recovery class for %s: %s", tool, resp.Error.Data.Code)
			}
		})
	}
	malformed := callReadRecoveryMCP(t, src, "repository_docs_search", map[string]any{"repo_id": "example/repo", "query": "fixture", "registration_id": "only-one-field"}, "--cache-path", cachePath)
	if malformed.Error.Data.Code != "repository_docs_source_selector_required" {
		t.Fatalf("invalid selector misreported as service failure: %s", malformed.Error.Data.Code)
	}
	var out, stderr bytes.Buffer
	flags := []string{"repo-docs", "search", "--format", "json", "--cache-path", cachePath, "--repo", "example/repo", "--registration-id", "reg-1", "--source-registration-id", "source-1", "--source-registration-generation", "1", "fixture"}
	if code := run(flags, strings.NewReader(""), &out, &stderr, src); code == 0 || out.Len() != 0 {
		t.Fatal("unavailable CLI docs read did not return an error")
	}
	var cli struct {
		Code        string `json:"failure_class"`
		Operation   string `json:"operation"`
		Remediation string `json:"remediation"`
	}
	if json.Unmarshal(stderr.Bytes(), &cli) != nil || cli.Code != "service_unavailable" || cli.Operation != "repository_docs_search" || !strings.Contains(cli.Remediation, "gitcode-mcp service start") || strings.Contains(stderr.String(), "synthetic-private") {
		t.Fatal("CLI documentation recovery did not match MCP")
	}
	out.Reset()
	stderr.Reset()
	flags = []string{"repo-docs", "search", "--format", "text", "--cache-path", cachePath, "--repo", "example/repo", "--registration-id", "only-one-field", "fixture"}
	if code := run(flags, strings.NewReader(""), &out, &stderr, src); code != 4 || !strings.Contains(stderr.String(), "repository_docs_source_selector_required") || strings.Contains(stderr.String(), "service start") {
		t.Fatal("invalid CLI authority was routed into the absent daemon")
	}
}
