package adminhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestSourceGraphQueryIsAuthenticatedCSRFBoundAndStrictlyTyped(t *testing.T) {
	calls := 0
	var captured SourceGraphQueryRequest
	c := New(Config{
		Assets: fstest.MapFS{"index.html": {Data: []byte("index")}},
		QuerySourceGraph: func(_ context.Context, req SourceGraphQueryRequest) (any, error) {
			calls++
			captured = req
			return map[string]any{"graph": map[string]any{"state": "ready"}}, nil
		},
	})
	cookie := authorizeObservationController(c, time.Now().Add(time.Hour))
	handler := c.handler()
	post := func(body string, cookiePresent bool, origin, csrf string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/admin/v1/graph/query", strings.NewReader(body))
		if cookiePresent {
			req.AddCookie(cookie)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
			req.Header.Set("Sec-Fetch-Site", "same-origin")
		}
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, req)
		return result
	}
	valid := `{"cache_ref":"cache-a","repo_id":"owner/repo","mode":"nodes","limit":1,"kind":"issue","query":"graph"}`
	if got := post(valid, false, "http://127.0.0.1:8080", "csrf"); got.Code != http.StatusUnauthorized {
		t.Fatalf("session gate: %d %s", got.Code, got.Body.String())
	}
	if got := post(valid, true, "http://attacker.example", "csrf"); got.Code != http.StatusForbidden {
		t.Fatalf("origin gate: %d %s", got.Code, got.Body.String())
	}
	if got := post(valid, true, "http://127.0.0.1:8080", ""); got.Code != http.StatusForbidden {
		t.Fatalf("CSRF gate: %d %s", got.Code, got.Body.String())
	}
	if got := post(`{"cache_ref":"cache-a","repo_id":"owner/repo","cache_path":"/private/cache.db"}`, true, "http://127.0.0.1:8080", "csrf"); got.Code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d %s", got.Code, got.Body.String())
	}
	if calls != 0 {
		t.Fatalf("rejected requests reached the graph provider: %d", calls)
	}
	got := post(valid, true, "http://127.0.0.1:8080", "csrf")
	if got.Code != http.StatusOK {
		t.Fatalf("valid graph request: %d %s", got.Code, got.Body.String())
	}
	if calls != 1 || captured.CacheRef != "cache-a" || captured.RepoID != "owner/repo" || captured.Mode != "nodes" || captured.Limit != 1 || captured.Kind != "issue" || captured.Query != "graph" {
		t.Fatalf("graph provider request mismatch: %+v calls=%d", captured, calls)
	}
	var response struct {
		APIVersion string `json:"api_version"`
		Result     struct {
			Graph struct {
				State string `json:"state"`
			} `json:"graph"`
		} `json:"result"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &response); err != nil || response.APIVersion != observationAPIVersion || response.Result.Graph.State != "ready" {
		t.Fatalf("graph response envelope: %s %v", got.Body.String(), err)
	}
}
