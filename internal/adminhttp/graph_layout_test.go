package adminhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSourceGraphLayoutEndpointAuthAndRequestContract(t *testing.T) {
	calls := 0
	var captured SourceGraphLayoutRequest
	c := New(Config{LayoutSourceGraph: func(_ context.Context, req SourceGraphLayoutRequest) (any, error) {
		calls++
		captured = req
		return map[string]any{"layout": map[string]any{"columns": 2}}, nil
	}})
	cookie := authorizeObservationController(c, time.Now().Add(time.Hour))
	handler := c.handler()
	post := func(body string, cookiePresent bool, origin, csrf string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/admin/v1/graph/layout", strings.NewReader(body))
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
	valid := `{"cache_ref":"cache-a","repo_id":"owner/repo","nodes":[{"id":"a","x":0,"y":0}],"edges":[{"source_id":"a","target_id":"a","weight":2}],"cell":42}`
	if got := post(valid, false, "http://127.0.0.1:8080", "csrf"); got.Code != http.StatusUnauthorized {
		t.Fatalf("session gate: %d %s", got.Code, got.Body.String())
	}
	if got := post(valid, true, "http://attacker.example", "csrf"); got.Code != http.StatusForbidden {
		t.Fatalf("origin gate: %d %s", got.Code, got.Body.String())
	}
	if got := post(valid, true, "http://127.0.0.1:8080", ""); got.Code != http.StatusForbidden {
		t.Fatalf("CSRF gate: %d %s", got.Code, got.Body.String())
	}
	if got := post(`{"cache_ref":"cache-a","repo_id":"owner/repo","nodes":[],"edges":[],"cache_path":"/private/cache.db"}`, true, "http://127.0.0.1:8080", "csrf"); got.Code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d %s", got.Code, got.Body.String())
	}
	if calls != 0 {
		t.Fatalf("rejected requests reached the layout provider: %d", calls)
	}
	got := post(valid, true, "http://127.0.0.1:8080", "csrf")
	if got.Code != http.StatusOK {
		t.Fatalf("valid layout request: %d %s", got.Code, got.Body.String())
	}
	if calls != 1 || captured.CacheRef != "cache-a" || captured.RepoID != "owner/repo" || len(captured.Nodes) != 1 || len(captured.Edges) != 1 || captured.Edges[0].Weight != 2 || captured.Cell != 42 {
		t.Fatalf("layout provider request mismatch: %+v calls=%d", captured, calls)
	}
	var response struct {
		APIVersion string `json:"api_version"`
		Result     struct {
			Layout struct {
				Columns int `json:"columns"`
			} `json:"layout"`
		} `json:"result"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &response); err != nil || response.APIVersion != observationAPIVersion || response.Result.Layout.Columns != 2 {
		t.Fatalf("layout response envelope: %s %v", got.Body.String(), err)
	}
}
