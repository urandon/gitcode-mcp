package service

import (
	"context"
	"fmt"
	"strings"

	"gitcode-mcp/internal/cache"
)

type MentionBackfillRequest struct {
	RepoID string
	Limit  int
}

func (s *Service) BackfillMentions(ctx context.Context, req MentionBackfillRequest) (cache.MentionBackfillResult, error) {
	if policyErr := s.authorizePolicy("BackfillMentions"); policyErr != nil {
		return zeroPolicyValue[cache.MentionBackfillResult](), policyErr
	}
	if strings.TrimSpace(req.RepoID) == "" {
		return cache.MentionBackfillResult{}, ErrInvalidQuery{Field: "repo_id", Message: "repo_id is required"}
	}
	limit := req.Limit
	if limit == 0 {
		limit = cache.DefaultMentionBackfillLimit
	}
	if limit < 1 || limit > cache.MaxMentionBackfillLimit {
		return cache.MentionBackfillResult{}, ErrInvalidQuery{Field: "limit", Message: fmt.Sprintf("limit must be between 1 and %d", cache.MaxMentionBackfillLimit)}
	}
	repoID, err := s.requireRepo(ctx, req.RepoID, "mentions-backfill")
	if err != nil {
		return cache.MentionBackfillResult{}, err
	}
	ctx, release, err := s.acquireBulkWriter(ctx, repoID, "mentions-backfill")
	if err != nil {
		return cache.MentionBackfillResult{}, err
	}
	defer release()
	return s.store.BackfillMentions(ctx, repoID, limit)
}
