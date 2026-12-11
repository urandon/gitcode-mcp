package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"gitcode-mcp/internal/cache"
)

const (
	CacheReadMatches         = "matches"
	CacheReadEmpty           = "cache_empty"
	CacheReadNoMatches       = "no_cached_matches"
	CacheReadPageExhausted   = "page_exhausted"
	CacheReadRecordNotCached = "record_not_cached"
	CacheReadOperatorHandoff = "Ask an operator or authorized instance to refresh this repository's cache, then retry."
)

// CacheReadEvidence describes only the selected repository in the current
// cache. It is independent of page scope and RAG chunk coverage.
type CacheReadEvidence struct {
	State          string `json:"state"`
	Scope          string `json:"scope"`
	RemoteCoverage string `json:"remote_coverage"`
}

func cacheReadEvidence(state string) *CacheReadEvidence {
	return &CacheReadEvidence{State: state, Scope: "selected_repository_cache", RemoteCoverage: "unknown"}
}

func (e CacheReadEvidence) Text() string {
	return fmt.Sprintf("cache_read_state=%s cache_scope=%s remote_coverage=%s\n", e.State, e.Scope, e.RemoteCoverage)
}

func observedCachePage(offset, count int) *CacheReadEvidence {
	switch {
	case count > 0:
		return cacheReadEvidence(CacheReadMatches)
	case offset > 0:
		return cacheReadEvidence(CacheReadPageExhausted)
	default:
		return cacheReadEvidence(CacheReadNoMatches)
	}
}

func (s *Service) sourceCachePage(ctx context.Context, repoID string, offset, count int) (*CacheReadEvidence, error) {
	if count > 0 {
		return observedCachePage(offset, count), nil
	}
	var present bool
	var err error
	if store, ok := s.store.(interface {
		HasRepositorySources(context.Context, string) (bool, error)
	}); ok {
		present, err = store.HasRepositorySources(ctx, repoID)
	} else {
		var rows []cache.Source
		rows, err = s.store.ListSources(ctx, cache.SourceFilter{RepoID: repoID, Limit: 1})
		present = len(rows) > 0
	}
	if err != nil {
		return nil, normalizeError(err, "sources", "")
	}
	if !present {
		return cacheReadEvidence(CacheReadEmpty), nil
	}
	return observedCachePage(offset, count), nil
}

// CacheReadError preserves the existing not_found / cache_empty classes.
// Refresh hints are derived from local configuration, never provider probes.
type CacheReadError struct {
	Evidence    *CacheReadEvidence
	RepoID      string
	collections []string
	remoteAlias string
	cause       error
}

func (e CacheReadError) Error() string {
	if e.Evidence.State == CacheReadEmpty {
		return "the selected repository cache contains no source records; remote coverage is unknown"
	}
	return "the requested record is not in the selected repository cache; remote coverage is unknown"
}

func (e CacheReadError) Unwrap() error { return e.cause }

// SyncArguments returns a bounded explicitly requested sync, not a guarantee
// that it will succeed or that it will establish complete coverage.
func (e CacheReadError) SyncArguments() map[string]any {
	if len(e.collections) == 0 {
		return nil
	}
	args := map[string]any{"repo_id": e.RepoID}
	for _, collection := range e.collections {
		args[collection] = true
	}
	if e.remoteAlias != "" {
		args["remote_alias"] = e.remoteAlias
	}
	return args
}

func (e CacheReadError) SyncCommand() string {
	if len(e.collections) == 0 {
		return ""
	}
	cmd := "gitcode-mcp sync --repo " + shellQuote(e.RepoID)
	for _, collection := range e.collections {
		cmd += " --" + strings.ReplaceAll(collection, "_", "-")
	}
	if e.remoteAlias != "" {
		cmd += " --input " + shellQuote(e.remoteAlias)
	}
	return cmd
}

func (s *Service) cachedRecordMiss(ctx context.Context, repoID, id, aliasType, aliasID string, cause error) error {
	if !IsNotFound(cause) {
		return cause
	}
	e := CacheReadError{Evidence: cacheReadEvidence(CacheReadRecordNotCached), RepoID: repoID, cause: cause}
	if aliasType == "" && aliasID == "" {
		aliasType, aliasID, _ = parseRecordRef(id)
	}
	// A stable ID or provider ID is not a repository-local number.
	number, err := strconv.Atoi(aliasID)
	if err != nil || number <= 0 {
		return e
	}
	switch aliasType {
	case "issue", "issues":
		e.setRefresh(ctx, s, SyncSelection{Issues: true}, fmt.Sprintf("issue:%d", number))
	case "pr", "pull", "pulls", "pull_request":
		e.setRefresh(ctx, s, SyncSelection{Pulls: true}, fmt.Sprintf("pr:%d", number))
	}
	return e
}

func (e *CacheReadError) setRefresh(ctx context.Context, s *Service, selection SyncSelection, alias string) {
	allowed, err := s.ResolveSyncSelection(ctx, e.RepoID, selection)
	if err == nil {
		e.collections, e.remoteAlias = allowed.Collections(), alias
	}
}

func sourceKindSyncSelection(kind string) (SyncSelection, bool) {
	switch kind {
	case "":
		return SyncSelection{}, true
	case "issue":
		return SyncSelection{Issues: true}, true
	case "issue_comment":
		return SyncSelection{IssueComments: true}, true
	case "wiki":
		return SyncSelection{Wiki: true}, true
	case "pull_request":
		return SyncSelection{Pulls: true}, true
	case "pr_comment":
		return SyncSelection{PRComments: true}, true
	default:
		return SyncSelection{}, false
	}
}
