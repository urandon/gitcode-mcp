package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/gitcode"
)

const detailRepo = "bounded-fixture"

// Prohibit the calls that made the historical reads unbounded.
type noDetailExpansion struct{ cache.Store }

func boundedFixtureService(store cache.Store) *Service {
	// Any provider call would invoke a method on the nil embedded client.
	return NewWithClient(noDetailExpansion{store}, struct{ gitcode.Client }{})
}

func (noDetailExpansion) GetSourceScoped(context.Context, string, string) (cache.Source, error) {
	panic("bounded reads must not hydrate full sources")
}
func (noDetailExpansion) GetBacklinksScoped(context.Context, string, string) ([]cache.Source, error) {
	panic("bounded detail must not hydrate backlinks")
}
func (noDetailExpansion) ListLinks(context.Context, cache.LinkFilter) ([]cache.Link, error) {
	panic("bounded detail must not hydrate outgoing links")
}

func detailStore(t *testing.T) *cache.SQLiteStore {
	t.Helper()
	ctx := context.Background()
	store, err := cache.NewInMemorySQLiteStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.AddRepository(ctx, cache.RepositoryBinding{RepoID: detailRepo, Owner: "example", Name: "fixture"}); err != nil {
		t.Fatal(err)
	}
	return store
}

func jsonSize(t *testing.T, data any) int {
	t.Helper()
	b, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return len(b)
}

func TestBoundedSourceBodyWindowsAndLegacyLinks(t *testing.T) {
	ctx := context.Background()
	store := detailStore(t)
	body := strings.Repeat("💡↔<x>\x00\n\\\"", 420)
	for id, value := range map[string]string{"ISSUE-42": body, "ISSUECOMMENT-42-c1": "reply", "ISSUE-43": ""} {
		if err := store.UpsertSource(ctx, cache.Source{RepoID: detailRepo, ID: id, Kind: "issue", Path: id + ".md", Title: id, Body: value}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.UpsertIdentity(ctx, cache.Identity{RepoID: detailRepo, SourceID: "ISSUE-42", Remote: cache.RemoteAlias{Type: "issue", ID: "42"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertLink(ctx, cache.Link{RepoID: detailRepo, SourceID: "ISSUECOMMENT-42-c1", TargetID: "ISSUE-42", Kind: "parent"}); err != nil {
		t.Fatal(err)
	}
	svc := boundedFixtureService(store)
	req := GetSourceRequest{RepoID: detailRepo, ID: "issue:42", View: CachedReadBounded, MaxBytes: MinDetailBytes}
	var concatenated strings.Builder
	for {
		record, err := svc.GetSource(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		page := record.BodyPage
		if page == nil || !page.LinksOmitted || page.BodyOffset != req.BodyOffset || record.ID != "ISSUE-42" || record.IssueNumber != 42 || len(record.Links)+len(record.Backlinks) != 0 {
			t.Fatalf("unexpected record/page metadata: %+v", page)
		}
		if size := jsonSize(t, record); size > req.MaxBytes || !utf8.ValidString(record.Body) {
			t.Fatalf("page %d: size=%d", req.BodyOffset, size)
		}
		concatenated.WriteString(record.Body)
		if !page.HasMore {
			if page.NextBodyOffset != nil {
				t.Fatal("terminal body page offered an offset")
			}
			break
		}
		next := req.BodyOffset + len(record.Body)
		if page.NextBodyOffset == nil || *page.NextBodyOffset != next || next <= req.BodyOffset {
			t.Fatalf("page did not advance by original body bytes: %+v", page)
		}
		req.BodyOffset = next
		req.ID = record.StableSourceID
	}
	if concatenated.String() != body {
		t.Fatal("body did not reassemble exactly")
	}
	req.BodyOffset = 1 // continuation byte inside the first rune
	var invalid ErrInvalidQuery
	if _, err := svc.GetSource(ctx, req); !errors.As(err, &invalid) || invalid.Field != "body_offset" {
		t.Fatalf("invalid byte boundary: %v", err)
	}
	req.ID, req.BodyOffset = "ISSUE-43", 0
	empty, err := svc.GetSource(ctx, req)
	if err != nil || empty.Body != "" || empty.BodyPage == nil || empty.BodyPage.HasMore {
		t.Fatalf("empty cached body: %+v %v", empty, err)
	}
	full, err := New(store).GetSource(ctx, GetSourceRequest{RepoID: detailRepo, ID: "ISSUE-42", View: CachedReadFull})
	if err != nil || full.Body != body || full.BodyPage != nil || len(full.Backlinks) != 1 {
		t.Fatalf("full legacy detail lost backlinks/body: %v", err)
	}
}

func TestBoundedSourceExactJSONByteBudget(t *testing.T) {
	ctx := context.Background()
	store := detailStore(t)
	id := "ISSUE-1"
	body := strings.Repeat("\x00💡", 120)
	if err := store.UpsertSource(ctx, cache.Source{RepoID: detailRepo, ID: id, Path: "issues/1.md", Kind: "issue", Body: body}); err != nil {
		t.Fatal(err)
	}
	svc := New(store)
	req := GetSourceRequest{RepoID: detailRepo, ID: id, View: CachedReadBounded}
	all, err := svc.GetSource(ctx, req)
	if err != nil || all.Body != body || all.BodyPage.HasMore {
		t.Fatalf("default body: %v", err)
	}
	for _, diff := range []int{0, -1} {
		req.MaxBytes = jsonSize(t, all) + diff
		result, err := svc.GetSource(ctx, req)
		if err != nil || result.BodyPage.HasMore != (diff < 0) || jsonSize(t, result) > req.MaxBytes {
			t.Fatalf("budget=%d body_page=%+v err=%v", req.MaxBytes, result.BodyPage, err)
		}
	}
}

func TestBoundedSourceRejectsMalformedCachedBytesBeforeReturningDeadOffset(t *testing.T) {
	ctx := context.Background()
	store := detailStore(t)
	source := cache.Source{RepoID: detailRepo, ID: "WIKI-BYTES", Kind: "wiki", Path: "wiki/bytes.md", Body: strings.Repeat("x", 2048)}
	if err := store.UpsertSource(ctx, source); err != nil {
		t.Fatal(err)
	}
	svc := boundedFixtureService(store)
	req := GetSourceRequest{RepoID: detailRepo, ID: source.ID, View: CachedReadBounded, MaxBytes: MinDetailBytes}
	first, err := svc.GetSource(ctx, req)
	if err != nil || first.BodyPage == nil || first.BodyPage.NextBodyOffset == nil {
		t.Fatalf("fixture must initially have a continuation: %v", err)
	}
	cut := *first.BodyPage.NextBodyOffset
	source.Body = source.Body[:cut] + "\x80" + source.Body[cut+1:]
	if err := store.UpsertSource(ctx, source); err != nil {
		t.Fatal(err)
	}
	var invalid ErrCachedBodyEncoding
	if got, err := svc.GetSource(ctx, req); !errors.As(err, &invalid) || got.BodyPage != nil {
		t.Fatalf("malformed byte at cut %d must be reported before issuing an offset: %v", cut, err)
	}
}

func TestBoundedPRDiscussionPagesWithoutBodyHydration(t *testing.T) {
	ctx := context.Background()
	store := detailStore(t)
	stamp := time.Unix(1, 0).UTC()
	yes, no := true, false
	huge := strings.Repeat("oversized cached comment\n", 6000)
	for i := 1; i <= 105; i++ {
		id := fmt.Sprintf("%03d", i)
		sourceID := "PRCOMMENT-7-" + id
		body := "small"
		if i == 2 {
			body = huge
		}
		if err := store.UpsertSource(ctx, cache.Source{RepoID: detailRepo, ID: sourceID, Kind: "pr_comment", Path: sourceID + ".md", Body: body}); err != nil {
			t.Fatal(err)
		}
		m := cache.PRReviewComment{RepoID: detailRepo, PRNumber: 7, CommentID: id, SourceID: sourceID, CreatedAt: stamp, UpdatedAt: stamp}
		if i == 1 {
			m.Resolved = &yes // resolved general comment, outside the long thread
		} else if i <= 103 {
			m.ReviewKind, m.Path, m.Line, m.DiscussionID = "inline", "sample.go", 2, "D7"
			if i != 2 {
				m.ParentID = "002"
				m.DiscussionID = "" // grouping through the cached parent must be stable
			}
			if i == 103 {
				m.Resolved = &no // later reply determines status on the first page too
			}
		} else if i == 105 {
			m.ParentID = "104" // two general notes in one unknown-resolution thread
		}
		if err := store.UpsertPRReviewComment(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	svc := boundedFixtureService(store)
	req := PRDiscussionRequest{RepoID: detailRepo, Number: 7, UnresolvedOnly: true, View: CachedReadBounded, Limit: 100, MaxBytes: MaxDetailBytes}
	a, err := svc.ListPRDiscussions(ctx, req)
	if err != nil || !a.BodiesOmitted || !a.HasMore || *a.NextOffset != 100 || len(a.Discussions) != 1 {
		t.Fatalf("first page: %+v %v", a.SourcePageContinuation, err)
	}
	if th := a.Discussions[0]; th.ID != "D7" || !th.Partial || !th.Replyable || th.ReplyDiscussionID != "D7" || *th.CommentOffset != 0 ||
		*th.CachedCommentCount != 102 || th.Resolved == nil || *th.Resolved || len(th.Comments) != 100 {
		t.Fatalf("incorrect inline fragment metadata: size=%d thread=%s", len(th.Comments), th.ID)
	}
	req.Offset = *a.NextOffset
	b, err := svc.ListPRDiscussions(ctx, req)
	if err != nil || b.HasMore || b.NextOffset != nil || len(b.Discussions) != 2 {
		t.Fatalf("second page: %+v %v", b.SourcePageContinuation, err)
	}
	inline, general := b.Discussions[0], b.Discussions[1]
	if inline.ID != "D7" || !inline.Partial || *inline.CommentOffset != 100 || inline.RootCommentID != "002" || inline.Comments[0].ParentID != "002" || len(inline.Comments) != 2 ||
		general.ID != "comment:104" || general.Partial || general.Replyable || general.Resolved != nil || len(general.Comments) != 2 {
		t.Fatal("incorrect terminal fragments")
	}
	check := func(p PRDiscussionsResult, seen map[string]bool) {
		t.Helper()
		for _, thread := range p.Discussions {
			for _, note := range thread.Comments {
				if note.Body != "" || note.BodyUnavailable || seen[note.SourceID] {
					t.Fatalf("duplicate or hydrated comment %s", note.SourceID)
				}
				seen[note.SourceID] = true
			}
		}
	}
	seen := map[string]bool{}
	check(a, seen)
	check(b, seen)
	if len(seen) != 104 {
		t.Fatalf("unique returned comments=%d", len(seen))
	}
	bodyPage, err := svc.GetSource(ctx, GetSourceRequest{RepoID: detailRepo, ID: a.Discussions[0].Comments[0].SourceID, View: CachedReadBounded})
	if err != nil || !bodyPage.BodyPage.HasMore || !strings.HasPrefix(huge, bodyPage.Body) {
		t.Fatalf("read a selected huge reply by stable id: %v", err)
	}
	full, err := New(store).ListPRDiscussions(ctx, PRDiscussionRequest{RepoID: detailRepo, Number: 7, View: CachedReadFull})
	if err != nil || full.SourcePageContinuation != nil || len(full.Discussions) != 3 || full.Discussions[1].Comments[0].Body != huge {
		t.Fatalf("full discussion compatibility: %v", err)
	}
	req.MaxBytes, req.Offset = MinDetailBytes, 0
	seen = map[string]bool{}
	for {
		page, err := svc.ListPRDiscussions(ctx, req)
		if err != nil || jsonSize(t, page) > req.MaxBytes {
			t.Fatalf("byte-bound comment page at %d: %v", req.Offset, err)
		}
		check(page, seen)
		if !page.HasMore {
			break
		}
		if page.NextOffset == nil || *page.NextOffset <= req.Offset || *page.NextOffset > req.Offset+req.Limit {
			t.Fatalf("invalid continuation: %+v", page.SourcePageContinuation)
		}
		req.Offset = *page.NextOffset
	}
	if len(seen) != 104 {
		t.Fatalf("byte-bound pages returned %d unique comments", len(seen))
	}
}

func TestBoundedPRDiscussionExactBudgetAndOversizeMetadata(t *testing.T) {
	ctx := context.Background()
	store := detailStore(t)
	for i := 1; i <= 2; i++ {
		id := fmt.Sprint(i)
		stable := "PRCOMMENT-9-" + id
		if err := store.UpsertSource(ctx, cache.Source{RepoID: detailRepo, ID: stable, Kind: "pr_comment", Path: stable + ".md"}); err != nil {
			t.Fatal(err)
		}
		if err := store.UpsertPRReviewComment(ctx, cache.PRReviewComment{RepoID: detailRepo, PRNumber: 9, CommentID: id, SourceID: stable, Author: strings.Repeat("<&", 90)}); err != nil {
			t.Fatal(err)
		}
	}
	svc := boundedFixtureService(store)
	// Change the variable-width timestamp precision later without changing
	// the cache; a budget at the exact boundary must still fit.
	svc.now = func() time.Time { return time.Unix(1, 0).UTC() }
	req := PRDiscussionRequest{RepoID: detailRepo, Number: 9, View: CachedReadBounded}
	both, err := svc.ListPRDiscussions(ctx, req)
	if err != nil || len(both.Discussions) != 2 || both.HasMore {
		t.Fatalf("default escaped metadata page: %v", err)
	}
	req.MaxBytes = jsonSize(t, both)
	svc.now = func() time.Time { return time.Unix(1, 123456781).UTC() }
	exact, err := svc.ListPRDiscussions(ctx, req)
	if err != nil || exact.HasMore || len(exact.Discussions) != 2 {
		t.Fatalf("both comments must fit exact byte budget: %v", err)
	}
	req.MaxBytes--
	smaller, err := svc.ListPRDiscussions(ctx, req)
	if err != nil || !smaller.HasMore || *smaller.NextOffset != 1 || len(smaller.Discussions) != 1 || jsonSize(t, smaller) > req.MaxBytes {
		t.Fatalf("one byte below exact budget must shorten page: %v", err)
	}
	req.MaxBytes = MinDetailBytes
	var invalid ErrInvalidQuery
	if _, err := svc.ListPRDiscussions(ctx, req); !errors.As(err, &invalid) || invalid.Field != "max_bytes" {
		t.Fatalf("irreducible row must fail explicitly, not loop or skip: %v", err)
	}
}

func TestBoundedPRRetainsOrphanMetadataAndMarksBodyUnavailable(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cache.db")
	store, err := cache.NewSQLiteStore(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.AddRepository(ctx, cache.RepositoryBinding{RepoID: detailRepo, Owner: "example", Name: "fixture"}); err != nil {
		t.Fatal(err)
	}
	const sourceID = "PRCOMMENT-9-1"
	if err := store.UpsertSource(ctx, cache.Source{RepoID: detailRepo, ID: sourceID, Kind: "pr_comment", Path: sourceID + ".md"}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertPRReviewComment(ctx, cache.PRReviewComment{RepoID: detailRepo, PRNumber: 9, CommentID: "1", DiscussionID: "D9", ReviewKind: "inline", SourceID: sourceID}); err != nil {
		t.Fatal(err)
	}
	// Reproduce a legacy disk cache with foreign keys disabled on the
	// writing connection: deleting the source leaves review metadata.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM sources WHERE repo_id = ? AND id = ?`, detailRepo, sourceID); err != nil {
		t.Fatal(err)
	}
	svc := boundedFixtureService(store)
	page, err := svc.ListPRDiscussions(ctx, PRDiscussionRequest{RepoID: detailRepo, Number: 9, View: CachedReadBounded})
	if err != nil || len(page.Discussions) != 1 || len(page.Discussions[0].Comments) != 1 {
		t.Fatalf("cached thread metadata must remain readable: %v", err)
	}
	thread := page.Discussions[0]
	if !thread.Comments[0].BodyUnavailable || thread.RootCommentID != "1" || thread.ReplyDiscussionID != "D9" || !strings.Contains(page.BoundedText(), "body_unavailable=true") {
		t.Fatal("orphaned review metadata must not advertise an available body")
	}
	var missing ErrNotFound
	if _, err := svc.GetSource(ctx, GetSourceRequest{RepoID: detailRepo, ID: sourceID, View: CachedReadBounded}); !errors.As(err, &missing) {
		t.Fatalf("expected the old body to be missing: %v", err)
	}
}
