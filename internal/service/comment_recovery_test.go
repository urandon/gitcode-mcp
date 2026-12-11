package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gitcode-mcp/internal/audit"
	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/gitcode"
)

func TestTopLevelCommentHTTPRecoveryNeverPostsAgain(t *testing.T) {
	for _, kind := range []string{"issues", "pulls"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			const body = "Fixture comment for recovery"
			const id = "782"
			var posts, reads, mode atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v5/repos/owner-a/repo-a/"+kind+"/42/comments" {
					t.Error("unexpected provider route")
					w.WriteHeader(404)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.Method {
				case http.MethodPost:
					posts.Add(1)
					if mode.Load() == -1 {
						w.WriteHeader(422)
						_, _ = fmt.Fprint(w, `{"message":"synthetic-private-provider-response"}`)
						return
					}
					if mode.Load() == 0 {
						socket, _, err := w.(http.Hijacker).Hijack()
						if err == nil {
							_ = socket.Close()
						}
						return
					}
					// A sparse POST response provides an authenticated note ID
					// but not evidence of the full submitted content.
					w.WriteHeader(201)
					fmt.Fprintf(w, `{"note_id":%s}`, id)
				case http.MethodGet:
					reads.Add(1)
					if r.URL.Query().Get("page") != "1" || r.URL.Query().Get("per_page") != "100" {
						t.Error("readback was not constrained to one page")
					}
					w.Header().Set("X-Next-Page", "2")
					switch mode.Load() {
					case 1:
						fmt.Fprintf(w, `[{"note_id":500,"body":%q}]`, body)
					case 2:
						fmt.Fprintf(w, `[{"note_id":%s,"body":"synthetic-private-provider-content"}]`, id)
					case 3:
						fmt.Fprintf(w, `[{"note_id":%s,"body":%q},{"note_id":%s,"body":%q}]`, id, body, id, body)
					case 4:
						http.Redirect(w, r, "/wrong-parent", http.StatusFound)
					default:
						fmt.Fprintf(w, `[{"note_id":%s,"body":%q}]`, id, body)
					}
				default:
					t.Error("unexpected provider method")
					w.WriteHeader(405)
				}
			}))
			defer server.Close()
			client, err := gitcode.NewHTTPClient(gitcode.Config{BaseURL: server.URL, MaxRetries: 2})
			if err != nil {
				t.Fatal("cannot make test provider")
			}
			db := filepath.Join(t.TempDir(), "cache.db")
			store, err := cache.NewSQLiteStore(ctx, db)
			if err != nil {
				t.Fatal("cannot make fixture cache")
			}
			defer func() { _ = store.Close() }()
			seedStore(t, ctx, store)
			if kind == "pulls" {
				at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
				if err := store.UpsertRecordGraph(ctx, cache.RecordGraph{Record: cache.Record{
					RepoID: "fixture-a", ID: "PR-42", Type: "pull_request", RemoteType: "pull_request", RemoteID: "42",
					Path: "pulls/42.md", Title: "Fixture PR", ContentHash: "fixture-pr", Status: "open",
					Provenance: cache.ProvenanceRemote, CreatedAt: at, UpdatedAt: at,
				}}); err != nil {
					t.Fatal("cannot seed pull request parent")
				}
			}
			submit := func() func(context.Context, WriteCommandRequest) (WriteCommandResult, error) {
				s := NewWithClient(store, client)
				s.providerMode, s.writeCredentialPresent = gitcode.ProviderModeLive, true
				if kind == "issues" {
					return s.AddComment
				}
				return s.AddPRComment
			}
			req := WriteCommandRequest{RepoID: "fixture-a", Mode: WriteModeLive, Number: 42, Body: body, IdempotencyKey: "unknown-key", RecoverOnly: true}
			_, err = submit()(ctx, req)
			assertCommentRecovery(t, err, "write_comment_receipt_missing", "check_original_cache")
			if posts.Load() != 0 || reads.Load() != 0 {
				t.Fatal("recover-only sent a request for a missing receipt")
			}
			req.RecoverOnly = false
			_, err = submit()(ctx, req)
			assertCommentRecovery(t, err, "write_ambiguous_remote", "operator_reconcile")
			if posts.Load() != 1 {
				t.Fatal("transport loss caused more than one POST")
			}
			req.RecoverOnly = true
			_, err = submit()(ctx, req)
			assertCommentRecovery(t, err, "write_ambiguous_remote", "operator_reconcile")
			if posts.Load() != 1 || reads.Load() != 0 {
				t.Fatal("an identity-less receipt should not search by body or re-POST")
			}

			// A different fixture operation models a response containing a
			// bound ID followed by incomplete confirmation, not a resubmit.
			req.IdempotencyKey, req.RecoverOnly = "known-key", false
			mode.Store(1)
			_, err = submit()(ctx, req)
			assertCommentRecovery(t, err, "write_ambiguous_remote", "recover_only")
			if err := store.Close(); err != nil {
				t.Fatal("cannot close fixture cache")
			}
			store, err = cache.NewSQLiteStore(ctx, db)
			if err != nil {
				t.Fatal("cannot reopen fixture cache")
			}
			req.RecoverOnly = true
			otherServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				t.Error("recovery attempted to contact a different provider origin")
				w.WriteHeader(500)
			}))
			defer otherServer.Close()
			other, err := gitcode.NewHTTPClient(gitcode.Config{BaseURL: otherServer.URL})
			if err != nil {
				t.Fatal("cannot make alternate fixture adapter")
			}
			otherService := NewWithClient(store, other)
			otherService.providerMode, otherService.writeCredentialPresent = gitcode.ProviderModeLive, true
			wrongOrigin := otherService.AddPRComment
			if kind == "issues" {
				wrongOrigin = otherService.AddComment
			}
			_, err = wrongOrigin(ctx, req)
			assertCommentRecovery(t, err, "write_ambiguous_remote", "operator_reconcile")
			var wrongRoute ErrWriteFailure
			if !errors.As(err, &wrongRoute) || wrongRoute.WritePhase != "route_mismatch" {
				t.Fatal("different provider origin was not rejected before HTTP")
			}
			for _, outcome := range []int32{1, 2, 3, 4} {
				mode.Store(outcome)
				_, err = submit()(ctx, req)
				assertCommentRecovery(t, err, "write_ambiguous_readback_failed", "recover_only")
				entry, readErr := store.GetAuditEventByKey(ctx, req.RepoID, req.IdempotencyKey)
				if readErr != nil || entry == nil || entry.Status != audit.StatusInProgress || entry.RemoteID != id {
					t.Fatal("unconfirmed readback changed the original fence")
				}
			}
			mode.Store(5)
			result, err := submit()(ctx, req)
			if err != nil || !result.Replayed || result.Status != "succeeded" || result.RemoteID != id {
				t.Fatalf("canonical GET did not settle the comment: %v", err)
			}
			record, err := store.GetRecord(ctx, req.RepoID, result.ID)
			if err != nil || (kind == "issues" && (len(record.Comments) != 1 || record.Comments[0].Body != body)) || (kind == "pulls" && record.Body != body) {
				t.Fatal("readback did not publish the confirmed content")
			}
			req.RecoverOnly = false
			result, err = submit()(ctx, req)
			if err != nil || result.Status != "already_applied" || posts.Load() != 2 || reads.Load() != 5 {
				t.Fatalf("completed replay changed provider request count: POST=%d GET=%d", posts.Load(), reads.Load())
			}
			mode.Store(-1)
			req.IdempotencyKey = "rejected-key"
			_, err = submit()(ctx, req)
			assertCommentRecovery(t, err, "api_validation", "correct_rejection")
			req.RecoverOnly = true
			_, err = submit()(ctx, req)
			assertCommentRecovery(t, err, "api_validation", "correct_rejection")
			if posts.Load() != 3 || reads.Load() != 5 {
				t.Fatal("recover-only sent a request for a rejected receipt")
			}
		})
	}
}

func assertCommentRecovery(t *testing.T, err error, code, action string) {
	t.Helper()
	var failure ErrWriteFailure
	if !errors.As(err, &failure) || failure.Code != code || failure.CommentRecovery == nil || failure.CommentRecovery.Action != action ||
		strings.Contains(err.Error(), "synthetic-private") {
		t.Fatalf("wanted %s/%s, got %v", code, action, err)
	}
}
