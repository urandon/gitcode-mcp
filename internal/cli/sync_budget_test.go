package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/capability"
	"gitcode-mcp/internal/gitcode"
	"gitcode-mcp/internal/mcp"
	"gitcode-mcp/internal/service"
)

type budgetLiveService struct{ *service.Service }

func (s *budgetLiveService) ProviderMode() gitcode.ProviderMode { return gitcode.ProviderModeLive }

func TestForegroundSyncHTTPBudgetParity(t *testing.T) {
	for _, transport := range []string{"CLI", "MCP"} {
		for _, collection := range []string{"issues", "pulls"} {
			t.Run(transport+"/"+collection, func(t *testing.T) {
				ctx := context.Background()
				store, err := cache.NewInMemorySQLiteStore(ctx)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = store.Close() })
				calls := []int{}
				var callsMu sync.Mutex
				var failTail atomic.Bool
				var failHead atomic.Bool
				observed := func() []int { callsMu.Lock(); defer callsMu.Unlock(); return append([]int(nil), calls...) }
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodGet || r.URL.Path != "/api/v5/repos/owner/repo/"+collection {
						t.Error("unexpected provider operation")
						w.WriteHeader(500)
						return
					}
					page, _ := strconv.Atoi(r.URL.Query().Get("page"))
					perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
					if perPage != 100 {
						t.Error("provider page size differs from shared default")
					}
					callsMu.Lock()
					calls = append(calls, page)
					callsMu.Unlock()
					if page == 2 && failTail.Load() || page == 1 && failHead.Load() {
						w.WriteHeader(http.StatusForbidden)
						return
					}
					items := []map[string]any{}
					for n := (page-1)*perPage + 1; n <= page*perPage && n <= 120; n++ {
						items = append(items, map[string]any{"id": fmt.Sprintf("provider-%d", n), "number": n, "title": fmt.Sprintf("Issue %d", n), "body": "bounded fixture", "state": "open", "comments": 0, "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-02T00:00:00Z", "labels": []string{}, "head": map[string]any{"ref": "topic"}, "base": map[string]any{"ref": "main"}})
					}
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(items)
				}))
				t.Cleanup(server.Close)
				if store.AddRepository(ctx, cache.RepositoryBinding{RepoID: "fixture", Owner: "owner", Name: "repo", APIBaseURL: server.URL, Scopes: []cache.RepositoryScope{cache.RepositoryScopeIssues}}) != nil {
					t.Fatal("binding setup failed")
				}
				client, err := gitcode.NewHTTPClient(gitcode.Config{BaseURL: server.URL, Timeout: time.Second, MaxRetries: 0})
				if err != nil {
					t.Fatal("adapter setup failed")
				}
				svc := &budgetLiveService{service.NewWithClient(store, client)}
				syncOnly, err := capability.CompilePolicy(false, capability.PolicyLayer{Source: "machine", Specification: &capability.Specification{Ceiling: capability.Rule{Allow: []string{"repo_status", "sync_live"}}}})
				if err != nil {
					t.Fatal(err)
				}
				for _, step := range []struct {
					name     string
					expand   bool
					fail     bool
					calls    int
					pages    int
					coverage string
					sources  int
				}{
					{"preview", false, false, 1, 1, "bounded", 100},
					{"cached prefix preview", false, false, 1, 1, "bounded", 100},
					{"failed expansion retains prefix", true, true, 2, 1, "partial", 100},
					{"explicit expansion", true, false, 2, 2, "complete", 120},
					{"all known explicit expansion", true, false, 2, 2, "complete", 120},
				} {
					failTail.Store(step.fail)
					before := len(observed())
					maxPages := 2
					if step.name == "explicit expansion" && collection == "issues" {
						maxPages = 1 // The unchanged first page does not consume the issue budget.
					}
					var raw json.RawMessage
					var wire strings.Builder
					if transport == "CLI" {
						args := []string{"sync", "--" + collection, "--progress", "off"}
						if step.expand {
							args = append(args, "--max-pages", strconv.Itoa(maxPages))
						}
						var exit int
						raw, exit = parityCLI(t, svc, args)
						if (exit != 0) != step.fail {
							t.Fatalf("%s CLI dispatch failed with exit%d", step.name, exit)
						}
					} else {
						args := map[string]any{collection: true}
						if step.expand {
							args["max_pages"] = maxPages
						}
						var code string
						raw, code = parityMCPCall(t, "sync_live", args, func(in io.Reader, out io.Writer) *mcp.Server {
							srv := mcp.NewWithToolAccess(in, io.MultiWriter(out, &wire), io.Discard, svc, nil, mcp.ToolAccessWrite)
							srv.SetCapabilityPolicy(syncOnly)
							return srv
						})
						if code != "" {
							t.Fatalf("%s MCP dispatch failed: %s", step.name, code)
						}
					}
					var result struct {
						TraversalStatus string                      `json:"traversal_status"`
						StopReason      string                      `json:"stop_reason"`
						PagesListed     int                         `json:"pages_listed"`
						RecordsListed   int                         `json:"records_listed"`
						Continuation    string                      `json:"continuation"`
						ForegroundWork  *service.ForegroundSyncWork `json:"foreground_work"`
					}
					if json.Unmarshal(raw, &result) != nil {
						t.Fatal("invalid sync result")
					}
					requests := observed()
					if len(requests)-before != step.calls || result.PagesListed != step.pages || result.TraversalStatus != step.coverage {
						t.Fatalf("%s calls=%d pages=%d coverage=%s", step.name, len(requests)-before, result.PagesListed, result.TraversalStatus)
					}
					work := result.ForegroundWork
					if work == nil || work.ListHTTPAttempts != uint64(step.calls) || work.ParentCommentsHTTPAttempts != 0 || work.OtherHTTPAttempts != 0 || work.PerPage != 100 || work.CoverageScope != "selected_traversal" || len(work.Collections) != 1 || work.Collections[0] != collection || work.PagesListed != result.PagesListed || work.RecordsListed != result.RecordsListed {
						t.Fatalf("foreground receipt did not match observed list work: %+v", work)
					}
					if !step.expand && (work.Mode != "preview" || work.MaxPages != 1 || work.IssuePRListPages != 1 || work.NextAction != "restart_same_selection_from_head_with_explicit_bounds") {
						t.Fatalf("preview receipt: %+v", work)
					}
					if step.expand && (work.Mode != "explicit_bounds" || work.MaxPages != maxPages || work.IssuePRListPages != 0) {
						t.Fatalf("explicit receipt: %+v", work)
					}
					if step.fail && work.NextAction != "inspect_stop_and_failures_before_retry" || step.coverage == "complete" && work.NextAction != "" {
						t.Fatalf("unsafe continuation: %+v", work)
					}
					if transport == "MCP" {
						var response struct {
							Result struct {
								Content []struct {
									Text string `json:"text"`
								} `json:"content"`
							} `json:"result"`
						}
						if json.Unmarshal([]byte(wire.String()), &response) != nil || len(response.Result.Content) != 1 || !strings.Contains(response.Result.Content[0].Text, work.Text()) || strings.Contains(response.Result.Content[0].Text, "maintenance") {
							t.Fatal("MCP text receipt drifts from structured narrow-role continuation")
						}
					}
					if step.coverage != "complete" && (result.Continuation == "" || result.StopReason == "end_of_collection") {
						t.Fatal("bounded preview omitted continuation or claimed complete coverage")
					}
					kind, remote := "issue", "issue"
					if collection == "pulls" {
						kind, remote = "pull_request", "pull_request"
					}
					sources, err := store.ListSources(ctx, cache.SourceFilter{RepoID: "fixture", Kind: kind})
					if err != nil || len(sources) != step.sources {
						t.Fatal("committed prefix/tail was not preserved")
					}
					frontier, found, err := store.GetSyncFrontier(ctx, "fixture", remote, "updated_at_desc", "state=all")
					if err != nil || !found || frontier.Status != step.coverage {
						t.Fatal("frontier coverage does not match proven traversal")
					}
					if !step.expand && requests[before] != 1 {
						t.Fatal("preview used an unsafe provider page cursor")
					}
				}
				if transport == "CLI" {
					args := []string{"sync", "--" + collection, "--progress", "off", "--details"}
					raw, exit := parityCLI(t, svc, args)
					var detailed service.SyncResourcesResult
					if exit != 0 || json.Unmarshal(raw, &detailed) != nil || detailed.ForegroundWork == nil || detailed.ForegroundWork.ListHTTPAttempts != 1 {
						t.Fatal("detailed CLI JSON did not retain the foreground receipt")
					}
					raw, exit = parityCLIFormat(t, svc, args, "text")
					if exit != 0 || !strings.Contains(string(raw), "sync_work=preview") || !strings.Contains(string(raw), "list_http_attempts=1") {
						t.Fatal("detailed CLI text did not retain the foreground receipt")
					}
					failHead.Store(true)
					raw, exit = parityCLI(t, svc, args)
					var failed struct {
						ForegroundWork *service.ForegroundSyncWork `json:"foreground_work"`
						FailureGroups  []struct {
							StatusCode int `json:"status_code"`
							Count      int `json:"count"`
						} `json:"failure_groups"`
						FailureDetails []struct {
							SourceID string `json:"source_id"`
						} `json:"failure_details"`
					}
					if exit == 0 || json.Unmarshal(raw, &failed) != nil || failed.ForegroundWork == nil || failed.ForegroundWork.ListHTTPAttempts != 1 || failed.ForegroundWork.TraversalStatus != "partial" || failed.ForegroundWork.FailureCount != 1 || failed.ForegroundWork.PagesListed != 0 || len(failed.FailureGroups) != 1 || failed.FailureGroups[0].Count != 1 || failed.FailureGroups[0].StatusCode != http.StatusForbidden || len(failed.FailureDetails) != 1 || failed.FailureDetails[0].SourceID == "" {
						t.Fatal("total CLI failure did not emit a machine-readable attempted-work receipt")
					}
				}
			})
		}
	}
}

func TestForegroundSyncErrorDetailsAreBoundedAndDoNotIncludeProviderText(t *testing.T) {
	failures := make([]service.ResourceError, 21)
	for i := range failures {
		failures[i] = service.ResourceError{SourceID: "ISSUE-42", RemoteType: "issue", FailureClass: "failure", Endpoint: "fixture-endpoint", Message: "fixture-provider-message"}
	}
	payload := map[string]any{}
	addForegroundSyncFailures(payload, failures, true)
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Groups  []syncFailureGroupSummary `json:"failure_groups"`
		Details []json.RawMessage         `json:"failure_details"`
		Omitted int                       `json:"failure_details_omitted"`
	}
	if json.Unmarshal(data, &result) != nil || len(result.Groups) != 1 || result.Groups[0].Count != 21 || len(result.Details) != 20 || result.Omitted != 1 || strings.Contains(string(data), "fixture-endpoint") || strings.Contains(string(data), "fixture-provider-message") {
		t.Fatal("total-failure receipt dropped aggregate evidence or leaked unrestricted provider detail")
	}
}

func TestForegroundSyncInvalidBoundsParity(t *testing.T) {
	for _, tc := range []struct {
		flag, key, value string
		number           int
	}{{"--max-pages", "max_pages", "-1", -1}, {"--max-records", "max_records", "-1", -1}, {"--per-page", "per_page", "101", 101}} {
		spy := &paritySyncSpy{Service: parityCache(t)}
		raw, exit := parityCLI(t, spy, []string{"sync", "--issues", tc.flag, tc.value})
		_, code := parityMCPCall(t, "sync_live", map[string]any{"issues": true, tc.key: tc.number}, func(in io.Reader, out io.Writer) *mcp.Server {
			return mcp.NewWithToolAccess(in, out, io.Discard, spy, nil, mcp.ToolAccessWrite)
		})
		if exit == 0 || code != "invalid_query" || !strings.Contains(string(raw), "invalid_query") || len(spy.requests) != 0 {
			t.Fatal("invalid bounds reached sync or typed validation diverged")
		}
	}
}
