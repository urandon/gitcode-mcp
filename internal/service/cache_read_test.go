package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/gitcode"
)

type cacheReadRemoteFixture struct {
	gitcode.Client
	remoteOnly gitcode.Issue
	calls      int
}

func (f *cacheReadRemoteFixture) GetIssue(_ context.Context, req gitcode.IssueRequest) (gitcode.Issue, error) {
	f.calls++
	if req.Number == f.remoteOnly.Number {
		return f.remoteOnly, nil
	}
	return gitcode.Issue{}, errors.New("unexpected issue number")
}

func (f *cacheReadRemoteFixture) GetPR(_ context.Context, req gitcode.PRRequest) (gitcode.PullRequest, error) {
	f.calls++
	return gitcode.PullRequest{Number: req.Number, Title: "Remote fixture PR", State: "open"}, nil
}

func (f *cacheReadRemoteFixture) ListIssueComments(context.Context, gitcode.IssueRequest) (gitcode.Page[gitcode.Comment], error) {
	f.calls++
	return gitcode.Page[gitcode.Comment]{}, nil
}

func TestCacheReadEvidenceIsNotRemoteCoverage(t *testing.T) {
	ctx := context.Background()
	store, err := cache.NewInMemorySQLiteStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	for _, repo := range []string{"populated", "empty"} {
		err := store.AddRepository(ctx, cache.RepositoryBinding{RepoID: repo, Owner: "fixture-owner", Name: repo, Scopes: []cache.RepositoryScope{cache.RepositoryScopeIssues}})
		if err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	row := cache.Source{RepoID: "populated", ID: "ISSUE-1", Kind: "issue", Path: "issues/1.md", Title: "Cached record", Status: "open", ContentHash: "fixture-digest", Provenance: cache.ProvenanceLive, CreatedAt: now, UpdatedAt: now}
	if err := store.UpsertSource(ctx, row); err != nil {
		t.Fatal(err)
	}
	provider := &cacheReadRemoteFixture{remoteOnly: gitcode.Issue{ID: "314159", Number: 2, Title: "remotefixtureonly", CreatedAt: now, UpdatedAt: now}}
	svc := NewWithClient(store, provider)
	svc.now = func() time.Time { return now }
	list, err := svc.ListSources(ctx, ListSourcesRequest{RepoID: row.RepoID})
	if err != nil || len(list.Results) != 1 || list.CacheRead == nil || list.CacheRead.State != CacheReadMatches || list.CacheRead.RemoteCoverage != "unknown" || !list.Results[0].UpdatedAt.Equal(now) {
		t.Fatalf("fresh cached record must not claim coverage: page=%+v err=%v", list, err)
	}
	_, err = svc.ListSources(ctx, ListSourcesRequest{RepoID: "empty"})
	var miss CacheReadError
	if !IsCacheEmpty(err) || !errors.As(err, &miss) || miss.Evidence.State != CacheReadEmpty || miss.Evidence.RemoteCoverage != "unknown" {
		t.Fatalf("another repository's sources masked empty cache: %v", err)
	}
	if miss.SyncArguments()["issues"] != true {
		t.Fatal("configured issues scope did not produce bounded refresh")
	}
	_, err = svc.ListSources(ctx, ListSourcesRequest{RepoID: "empty", Provenance: string(cache.ProvenanceFixture)})
	if !errors.As(err, &miss) || miss.SyncArguments() != nil {
		t.Fatal("live refresh cannot populate a fixture-only query")
	}
	result, err := svc.SearchSources(ctx, SearchSourcesRequest{RepoID: row.RepoID, Query: provider.remoteOnly.Title})
	if err != nil || len(result.Results) != 0 || result.CacheRead == nil || result.CacheRead.State != CacheReadNoMatches || result.CacheRead.RemoteCoverage != "unknown" || result.FallbackReason != "rag_disabled" {
		t.Fatalf("unseen remote-only record changed the local result: page=%+v err=%v", result, err)
	}
	_, err = svc.GetSource(ctx, GetSourceRequest{RepoID: row.RepoID, ID: "issue:2", View: CachedReadBounded})
	if !IsNotFound(err) || !errors.As(err, &miss) || miss.Evidence.State != CacheReadRecordNotCached || miss.SyncArguments()["remote_alias"] != "issue:2" {
		t.Fatalf("bounded detail miss: %v", err)
	}
	_, err = svc.GetBacklinks(ctx, GetBacklinksRequest{RepoID: row.RepoID, ID: "issue:2"})
	if !IsNotFound(err) || !errors.As(err, &miss) || miss.Evidence.State != CacheReadRecordNotCached {
		t.Fatalf("backlink target miss: %v", err)
	}
	if provider.calls != 0 {
		t.Fatalf("a cache read contacted the remote fixture: %d calls", provider.calls)
	}
	remote, err := provider.GetIssue(ctx, gitcode.IssueRequest{Number: 2})
	if err != nil || remote.Number != 2 {
		t.Fatal("fixture must actually contain the unseen remote record")
	}

	original, err := svc.SyncToCache(ctx, SyncRequest{RepoID: row.RepoID, RemoteAlias: "issue:2", IdempotencyKey: "fixture-original"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.GetSource(ctx, GetSourceRequest{RepoID: row.RepoID, ID: "issues:002"})
	if !errors.As(err, &miss) || miss.SyncArguments()["remote_alias"] != "issue:2" {
		t.Fatal("targeted refresh must use the canonical provider alias")
	}
	refreshed, err := svc.SyncToCache(ctx, SyncRequest{RepoID: row.RepoID, RemoteAlias: miss.SyncArguments()["remote_alias"].(string), IdempotencyKey: "fixture-refresh"})
	if err != nil || refreshed.Record.StableSourceID != original.Record.StableSourceID || refreshed.Counts.Inserted != 0 {
		t.Fatalf("noncanonical read alias caused a duplicate: result=%+v err=%v", refreshed, err)
	}
	lookup, err := svc.GetSource(ctx, GetSourceRequest{RepoID: row.RepoID, ID: "gitcode_issue_id:314159"})
	if err != nil || lookup.ID != original.Record.StableSourceID {
		t.Fatal("refresh must not rebind the provider ID to another cached record")
	}

	// A pull request refresh can store a canonical alias different from the
	// user's input. The returned stable ID is the correct retry target.
	_, err = svc.GetSource(ctx, GetSourceRequest{RepoID: row.RepoID, ID: "pr:99"})
	if !errors.As(err, &miss) || miss.SyncArguments()["remote_alias"] != "pr:99" {
		t.Fatal("known pull request alias did not produce targeted refresh")
	}
	synced, err := svc.SyncToCache(ctx, SyncRequest{RepoID: row.RepoID, RemoteAlias: miss.SyncArguments()["remote_alias"].(string)})
	if err != nil || synced.Record.StableSourceID == "" {
		t.Fatalf("explicit fixture refresh did not return retry identity: %v", err)
	}
	if _, err := svc.GetSource(ctx, GetSourceRequest{RepoID: row.RepoID, ID: synced.Record.StableSourceID}); err != nil {
		t.Fatalf("retry by returned stable source ID failed: %v", err)
	}
}
