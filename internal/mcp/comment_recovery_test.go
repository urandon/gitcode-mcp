package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"gitcode-mcp/internal/service"
)

type commentRecoverySpy struct {
	serviceInterface
	calls int
	req   service.WriteCommandRequest
}

func (s *commentRecoverySpy) AddComment(_ context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
	s.calls++
	s.req = req
	return service.WriteCommandResult{}, service.ErrWriteFailure{
		Code: "write_ambiguous_remote", WritePhase: "post_ambiguous", IdempotencyKey: req.IdempotencyKey,
		Reconciliation:  "Ask the operator. Do not use a new key.",
		CommentRecovery: &service.CommentRecovery{State: "unconfirmed", Action: "operator_reconcile", Evidence: "No POST-bound ID is known."},
		Cause:           errors.New("synthetic-private-provider-response"),
	}
}

func TestMCPCommentRecoveryModeAndTextError(t *testing.T) {
	svc := &commentRecoverySpy{}
	h := NewRPCHandlerWithToolAccess(svc, ToolAccessWrite)
	call := func(tool string, key string) *response {
		id := json.RawMessage("1")
		arguments, _ := json.Marshal(map[string]any{"name": tool, "arguments": map[string]any{
			"repo_id": "example/repo", "number": 42, "body": "fixture",
			"write_mode": "recover_only", "idempotency_key": key,
		}})
		params := json.RawMessage(arguments)
		out, ok := h.Handle(context.Background(), request{JSONRPC: "2.0", ID: &id, Method: "tools/call", Params: &params})
		if !ok || out.Error == nil {
			t.Fatal("expected a refusal or recovery status")
		}
		return out
	}
	for _, invalid := range []struct{ tool, key string }{{"add_issue_comment", ""}, {"update_issue", "old-key"}} {
		if got := call(invalid.tool, invalid.key); got.Error.Data.Code != "invalid_arguments" {
			t.Fatal("invalid recovery mode reached a write")
		}
	}
	if svc.calls != 0 {
		t.Fatal("invalid recovery called the backend")
	}
	got := call("add_issue_comment", "old-key")
	if svc.calls != 1 || !svc.req.RecoverOnly || svc.req.IdempotencyKey != "old-key" {
		t.Fatal("recover-only was not preserved at the service boundary")
	}
	data := got.Error.Data
	raw, _ := json.Marshal(got)
	if !strings.Contains(got.Error.Message, "Do not use a new key") || data.CommentRecovery == nil || data.CommentRecovery.Action != "operator_reconcile" ||
		data.Code != "write_ambiguous_remote" || strings.Contains(string(raw), "synthetic-private") {
		t.Fatal("unsafe or incomplete recovery error")
	}
}
