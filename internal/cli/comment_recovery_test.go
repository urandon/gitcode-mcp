package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"gitcode-mcp/internal/service"
)

func TestCLICommentRecoveryFlagAndError(t *testing.T) {
	for _, command := range []string{"add-issue-comment", "add-pr-comment"} {
		opts, _, err := parseOptions(command, []string{"--repo", "example/repo", "--number", "42", "--body", "fixture", "--recover-only", "--idempotency-key", "original"})
		if err != nil || validateWriteOptions(command, opts) != nil || !writeRequest(opts).RecoverOnly || writeRequest(opts).IdempotencyKey != "original" {
			t.Fatal("original recovery request did not reach service options")
		}
	}
	err := service.ErrWriteFailure{
		Code: "write_comment_receipt_missing", WritePhase: "receipt_not_found", IdempotencyKey: "original",
		Reconciliation:  "Check the original cache; do not post again.",
		CommentRecovery: &service.CommentRecovery{State: "unconfirmed", Action: "check_original_cache", Evidence: "No receipt exists in the selected cache."},
	}
	for _, format := range []string{"text", "json"} {
		var out bytes.Buffer
		if code := writeCommandError(&out, format, startupPlan{ProviderMode: "live-http"}, err); code == 0 || !strings.Contains(out.String(), "do not post again") || strings.Contains(out.String(), "http_attempted") {
			t.Fatal("expected actionable comment recovery error")
		}
		if format == "json" {
			var data struct {
				Code  string                  `json:"failure_class"`
				State service.CommentRecovery `json:"comment_recovery"`
			}
			if json.Unmarshal(out.Bytes(), &data) != nil || data.Code != err.Code || data.State.Action != "check_original_cache" {
				t.Fatal("CLI lost the typed recovery diagnostic")
			}
		}
	}
}
