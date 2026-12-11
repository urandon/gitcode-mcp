package cli

import (
	"bytes"
	"strings"
	"testing"

	"gitcode-mcp/internal/service"
)

func TestCachedPageContinuationVisibleBeforeLongCLIText(t *testing.T) {
	const budget = 2 << 10
	longRow := strings.Repeat("fixture ", budget/4) + "row-end"
	next := 100
	page := service.SourcePageContinuation{HasMore: true, NextOffset: &next, PageScope: "cached_matches"}
	for _, tt := range []struct {
		name   string
		render func(*bytes.Buffer)
	}{
		{"list", func(w *bytes.Buffer) {
			renderListText(w, service.ListSourcesResult{SourcePageContinuation: page, Results: []service.SourceSummary{{Title: longRow}}})
		}},
		{"search", func(w *bytes.Buffer) {
			renderSearchText(w, service.SearchSourcesResult{SourcePageContinuation: page, Results: []service.SearchSourceResult{{Snippet: longRow}}})
		}},
		{"backlinks", func(w *bytes.Buffer) {
			renderBacklinksText(w, service.BacklinksResult{SourcePageContinuation: page,
				Backlinks: []service.BacklinkResult{{SourceSummary: service.SourceSummary{Title: longRow}}}})
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			tt.render(&out)
			if out.Len() <= budget || !strings.Contains(out.String()[:budget], page.Text()) || !strings.Contains(out.String(), "row-end") {
				t.Fatal("continuation must be visible in the first 2 KiB without dropping rows")
			}
		})
	}
}
