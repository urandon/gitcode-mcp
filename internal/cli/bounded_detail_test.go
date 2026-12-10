package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/service"
)

func TestCLIBoundedDetailDefaultsAndContinuation(t *testing.T) {
	ctx := context.Background()
	store := populatedStore(t)
	defer store.Close()
	const repo = "fixture-a"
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
	factory := func(context.Context, string) (queryService, func() error, error) { return service.New(store), nil, nil }
	run := func(args ...string) []byte {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := executeWithFactory(append([]string{args[0], "--repo", repo}, args[1:]...), &out, &stderr, factory); code != 0 {
			t.Fatalf("run %q: %s", args, stderr.String())
		}
		return out.Bytes()
	}
	var threads service.PRDiscussionsResult
	if err := json.Unmarshal(run("pr-discussions", "--number", "7", "--limit", "1", "--format", "json"), &threads); err != nil {
		t.Fatal(err)
	}
	if !threads.BodiesOmitted || !threads.HasMore || *threads.NextOffset != 1 || !threads.Discussions[0].Partial {
		t.Fatal("CLI default did not page grouped comment metadata")
	}
	var next service.PRDiscussionsResult
	if err := json.Unmarshal(run("pr-review-discussions", "--number", "7", "--limit", "1", "--offset", "1", "--format", "json"), &next); err != nil {
		t.Fatal(err)
	}
	if next.HasMore || next.Discussions[0].Comments[0].SourceID != "PRCOMMENT-7-302" {
		t.Fatal("CLI comment offset did not reach the next reply")
	}
	if text := string(run("pr-discussions", "--number", "7", "--limit", "1")); !strings.Contains(text, "next_offset=1") || !strings.Contains(text, `source_id="PRCOMMENT-7-301"`) {
		t.Fatal("CLI text omitted selection or continuation")
	}
	var source service.SourceRecord
	if err := json.Unmarshal(run("get", "--max-bytes", "1024", "--format", "json", "PRCOMMENT-7-301"), &source); err != nil {
		t.Fatal(err)
	}
	if source.BodyPage == nil || !source.BodyPage.HasMore || len(source.Body) >= len(body) {
		t.Fatal("CLI default did not bound the requested comment body")
	}
	var full service.SourceRecord
	if err := json.Unmarshal(run("get", "--view", "full", "--format", "json", "PRCOMMENT-7-301"), &full); err != nil {
		t.Fatal(err)
	}
	if full.Body != body || full.BodyPage != nil {
		t.Fatal("CLI full view did not preserve legacy body")
	}
}
