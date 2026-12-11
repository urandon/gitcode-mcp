package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"gitcode-mcp/internal/service"
)

type commentRecoverySpy struct {
	serviceInterface
	calls int
	req   service.WriteCommandRequest
}

type confirmedCommentReceiptStub struct {
	serviceInterface
	result service.WriteCommandResult
}

func (s confirmedCommentReceiptStub) AddComment(context.Context, service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.result, nil
}

func (s confirmedCommentReceiptStub) AddPRComment(context.Context, service.WriteCommandRequest) (service.WriteCommandResult, error) {
	return s.result, nil
}

func TestMCPConfirmedCommentTextReceipt(t *testing.T) {
	const id = "9007199254740993"
	for _, action := range []struct {
		tool, command, parent string
	}{
		{"add_issue_comment", "add-comment", "issue_number=42"},
		{"add_pr_comment", "add-pr-comment", "pr_number=42"},
	} {
		for _, scenario := range []struct {
			status, mode, remoteID string
			confirmed              bool
		}{
			{"succeeded", "live", id, true},
			{"already_applied", "recover_only", id, true},
			{"in_progress", "recover_only", id, false},
			{"succeeded", "live", "", false},
			{"succeeded", "live", "941\nstatus=succeeded", false},
		} {
			t.Run(action.tool+"/"+scenario.status+"/"+scenario.mode+"/"+fmt.Sprint(scenario.confirmed), func(t *testing.T) {
				want := service.WriteCommandResult{Command: action.command, Status: scenario.status, RemoteID: scenario.remoteID}
				if action.command == "add-comment" {
					want.TargetKind, want.StableSourceID, want.IssueNumber = "issue", "ISSUE-42", 42
				} else {
					want.TargetKind, want.RemoteNumber = "pull_request", 42
				}
				h := NewRPCHandlerWithToolAccess(confirmedCommentReceiptStub{result: want}, ToolAccessWrite)
				args := mustUXJSON(map[string]any{"repo_id": "example/repo", "number": 42, "body": "fixture",
					"write_mode": scenario.mode, "idempotency_key": "original"})
				resp := uxRPC(context.Background(), h, "tools/call", toolCallParams{Name: action.tool, Arguments: args})
				if resp.Error != nil {
					t.Fatal("expected a receipt result")
				}
				plain, structured := uxChannels(resp)
				firstLine, _, _ := strings.Cut(plain, "\n")
				if scenario.confirmed {
					if !strings.Contains(firstLine, "comment_id="+id) || !strings.Contains(firstLine, action.parent) {
						t.Fatalf("receipt did not distinguish original comment and parent: %q", firstLine)
					}
				} else if strings.Contains(plain, "comment_id=") {
					t.Fatal("text presented an unconfirmed or unsafe comment identity")
				}
				encoded, err := json.Marshal(want)
				if err != nil || string(structured) != string(encoded) {
					t.Fatal("text receipt changed the existing structured result")
				}
			})
		}
	}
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
	if !strings.Contains(got.Error.Message, "Do not use a new key") || strings.Contains(got.Error.Message, "comment_id=") || data.CommentRecovery == nil || data.CommentRecovery.Action != "operator_reconcile" ||
		data.Code != "write_ambiguous_remote" || strings.Contains(string(raw), "synthetic-private") {
		t.Fatal("unsafe or incomplete recovery error")
	}
}
