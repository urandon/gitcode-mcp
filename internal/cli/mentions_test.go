package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/service"
)

func TestMentionBackfillCLIBoundedResumeAndValidation(t *testing.T) {
	ctx := context.Background()
	store := populatedStore(t)
	defer store.Close()
	factoryCalls := 0
	factory := func(context.Context, string) (queryService, func() error, error) {
		factoryCalls++
		return service.New(store), nil, nil
	}
	var help, helpErr bytes.Buffer
	if code := executeWithFactory([]string{"mentions-backfill", "--help"}, &help, &helpErr, factory); code != 0 || !strings.Contains(help.String(), "Advance one local mention projection slice") || factoryCalls != 0 {
		t.Fatalf("help must work without repo/cache: code=%d error=%q", code, helpErr.String())
	}
	run := func(args ...string) (int, string, string) {
		t.Helper()
		var out, errOut bytes.Buffer
		code := executeWithFactory(append([]string{"mentions-backfill", "--repo", "fixture-a"}, args...), &out, &errOut, factory)
		return code, out.String(), errOut.String()
	}
	for _, args := range [][]string{{"--limit", "0"}, {"--limit", "33"}, {"--live"}, {"--dry-run"}, {"--offset", "0"}} {
		if code, _, _ := run(args...); code == 0 || factoryCalls != 0 {
			t.Fatalf("invalid options should fail before cache construction: %v", args)
		}
	}
	code, text, stderr := run("--limit", "1")
	if code != 0 || !strings.Contains(text, "scanned: 1") || !strings.Contains(text, "Repeat this command") {
		t.Fatalf("first text slice code=%d stdout=%q stderr=%q", code, text, stderr)
	}
	code, structured, stderr := run("--format", "json")
	var end cache.MentionBackfillResult
	if code != 0 || json.Unmarshal([]byte(structured), &end) != nil || !end.Complete || end.ScannedTotal <= 1 || end.RepoID != "fixture-a" {
		t.Fatalf("resumed structured slice code=%d stdout=%q stderr=%q", code, structured, stderr)
	}
	if _, err := store.GetRepository(ctx, "fixture-a"); err != nil {
		t.Fatal(err)
	}
}
