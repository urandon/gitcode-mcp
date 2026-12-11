package service

import "fmt"

// SourceQueryPage is the shared public source-list/search/backlinks page contract.
// Zero is the service-level omission sentinel; transports reject explicit zero.
const (
	DefaultSourceQueryLimit = 20
	MaxSourceQueryLimit     = 100
)

const (
	pageScopeCache  = "cached_matches"
	pageScopeHybrid = "hybrid_candidate_window"
)

// SourcePageContinuation describes this read, not provider coverage or a snapshot.
type SourcePageContinuation struct {
	HasMore    bool               `json:"has_more"`
	NextOffset *int               `json:"next_offset,omitempty"`
	PageScope  string             `json:"page_scope"`
	CacheRead  *CacheReadEvidence `json:"cache_read,omitempty"`
}

func sourcePageContinuation(scope string, offset, limit int, more bool) SourcePageContinuation {
	page := SourcePageContinuation{HasMore: more, PageScope: scope}
	if more {
		next := offset + limit
		page.NextOffset = &next
	}
	return page
}

func (p SourcePageContinuation) Text() string {
	text := fmt.Sprintf("page_scope=%s has_more=%t", p.PageScope, p.HasMore)
	if p.NextOffset != nil {
		text += fmt.Sprintf(" next_offset=%d", *p.NextOffset)
	}
	text += "\n"
	if p.CacheRead != nil {
		text += p.CacheRead.Text()
	}
	return text
}

func SourceQueryPage(limit, offset int) (int, error) {
	if limit == 0 {
		limit = DefaultSourceQueryLimit
	}
	if limit < 1 || limit > MaxSourceQueryLimit {
		return 0, ErrInvalidQuery{Field: "limit", Message: "limit must be between 1 and 100"}
	}
	// Prevent limit+offset integer overflow before storage/query allocation.
	if offset < 0 || offset > int(^uint(0)>>1)-limit {
		return 0, ErrInvalidQuery{Field: "offset", Message: "offset must be non-negative and leave room for limit"}
	}
	return limit, nil
}
