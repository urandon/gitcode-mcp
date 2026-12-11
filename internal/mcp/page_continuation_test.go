package mcp

import (
	"strings"
	"testing"

	"gitcode-mcp/internal/service"
)

func TestMCPSourcePageContinuationInStructuredAndText(t *testing.T) {
	store := populatedStore(t)
	defer store.Close()
	handler := NewRPCHandlerWithToolAccess(service.New(store), ToolAccessRead)
	for _, tt := range []struct {
		tool, args string
		more       bool
	}{
		{"list_sources", `{"repo_id":"fixture-a","limit":1}`, true},
		{"search_sources", `{"repo_id":"fixture-a","query":"parity","mode":"full_text","limit":100}`, false},
		{"source_backlinks", `{"repo_id":"fixture-a","id":"ISSUE-42","limit":100}`, false},
	} {
		t.Run(tt.tool, func(t *testing.T) {
			wire := readDiscoveryResult(t, handler, tt.tool, tt.args)
			var page service.SourcePageContinuation
			decodeStructured(t, wire, &page)
			if page.PageScope != "cached_matches" || page.HasMore != tt.more ||
				(tt.more && (page.NextOffset == nil || *page.NextOffset != 1)) || (!tt.more && page.NextOffset != nil) {
				t.Fatalf("unexpected page: %+v", page)
			}
			if len(wire.Content) != 1 {
				t.Fatal("MCP text should be one content item")
			}
			plain := wire.Content[0].Text
			if tt.tool == "search_sources" {
				// Search mode and any fallback stay ahead of the common page header.
				_, plain, _ = strings.Cut(plain, "\n")
				if strings.HasPrefix(plain, "fallback_reason: ") {
					_, plain, _ = strings.Cut(plain, "\n")
				}
			}
			if !strings.HasPrefix(plain, page.Text()) {
				t.Fatal("MCP text prefix did not carry the same continuation")
			}
		})
	}
}
