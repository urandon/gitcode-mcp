package mcp

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/service"
)

func TestMCPBoundedDetailDefaultsAndContinuation(t *testing.T) {
	ctx := context.Background()
	store := populatedStore(t)
	defer store.Close()
	const repo = "fixture-a"
	const sourceID = "PRCOMMENT-7-301"
	body := strings.Repeat("💡\n", 500)
	for i := 301; i <= 302; i++ {
		id := fmt.Sprint(i)
		stable := "PRCOMMENT-7-" + id
		if err := store.UpsertSource(ctx, cache.Source{RepoID: repo, ID: stable, Kind: "pr_comment", Path: stable + ".md", Body: body}); err != nil {
			t.Fatal(err)
		}
		if err := store.UpsertPRReviewComment(ctx, cache.PRReviewComment{RepoID: repo, PRNumber: 7, SourceID: stable, CommentID: id, DiscussionID: "D7", ReviewKind: "inline"}); err != nil {
			t.Fatal(err)
		}
	}
	handler := NewRPCHandlerWithToolAccess(service.New(store), ToolAccessRead)
	wire := readDiscoveryResult(t, handler, "list_pr_discussions", `{"repo_id":"fixture-a","number":7,"limit":1}`)
	var threads service.PRDiscussionsResult
	decodeStructured(t, wire, &threads)
	if !threads.BodiesOmitted || !threads.HasMore || *threads.NextOffset != 1 || !threads.Discussions[0].Partial ||
		threads.Discussions[0].Comments[0].SourceID != sourceID || !strings.Contains(wire.Content[0].Text, `source_id="PRCOMMENT-7-301"`) ||
		!strings.Contains(wire.Content[0].Text, "next_offset=1") {
		t.Fatal("default PR detail did not provide bounded selection and text continuation")
	}
	wire = readDiscoveryResult(t, handler, "get_source", `{"repo_id":"fixture-a","id":"PRCOMMENT-7-301","max_bytes":1024}`)
	var first service.SourceRecord
	decodeStructured(t, wire, &first)
	if first.BodyPage == nil || !first.BodyPage.HasMore || !strings.Contains(wire.Content[0].Text, "next_body_offset=") {
		t.Fatal("default get did not provide a bounded body")
	}
	wire = readDiscoveryResult(t, handler, "get_source", fmt.Sprintf(`{"repo_id":"fixture-a","id":"PRCOMMENT-7-301","body_offset":%d}`, *first.BodyPage.NextBodyOffset))
	var rest service.SourceRecord
	decodeStructured(t, wire, &rest)
	if first.Body+rest.Body != body || rest.BodyPage.HasMore {
		t.Fatal("body continuation did not reconstruct the cached input")
	}
	wire = readDiscoveryResult(t, handler, "list_pr_discussions", `{"repo_id":"fixture-a","number":7,"view":"full"}`)
	var legacy service.PRDiscussionsResult
	decodeStructured(t, wire, &legacy)
	if legacy.BodiesOmitted || legacy.SourcePageContinuation != nil || len(legacy.Discussions[0].Comments) != 2 || legacy.Discussions[0].Comments[0].Body != body {
		t.Fatal("full compatibility route lost preexisting output")
	}
}
