package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"gitcode-mcp/internal/cache"
)

const (
	CachedReadBounded  = "bounded"
	CachedReadFull     = "full"
	DefaultDetailBytes = 16 * 1024
	MinDetailBytes     = 1024
	MaxDetailBytes     = 64 * 1024
)

// CachedReadView defaults to the bounded public view. Direct service calls
// without a view retain the historical contract.
func CachedReadView(view string) string {
	if view == "" {
		return CachedReadBounded
	}
	return view
}

func detailBudget(view string, maxBytes int, paged bool) (int, error) {
	switch view {
	case "", CachedReadFull:
		if maxBytes != 0 || paged {
			return 0, ErrInvalidQuery{Field: "view", Message: "pagination and max_bytes require the bounded view"}
		}
		return 0, nil
	case CachedReadBounded:
		if maxBytes == 0 {
			return DefaultDetailBytes, nil
		}
		if maxBytes < MinDetailBytes || maxBytes > MaxDetailBytes {
			return 0, ErrInvalidQuery{Field: "max_bytes", Message: "max_bytes must be between 1024 and 65536"}
		}
		return maxBytes, nil
	default:
		return 0, ErrInvalidQuery{Field: "view", Message: "view must be bounded or full"}
	}
}

// SourceBodyPage indicates one bounded cached record without embedded links.
// Offsets are bytes of the original UTF-8 body, not offsets in its JSON form.
type SourceBodyPage struct {
	BodyOffset     int  `json:"body_offset"`
	HasMore        bool `json:"has_more"`
	NextBodyOffset *int `json:"next_body_offset,omitempty"`
	LinksOmitted   bool `json:"links_omitted"`
}

func (p SourceBodyPage) Text() string {
	line := fmt.Sprintf("body_offset=%d has_more=%t links_omitted=%t", p.BodyOffset, p.HasMore, p.LinksOmitted)
	if p.NextBodyOffset != nil {
		line += fmt.Sprintf(" next_body_offset=%d", *p.NextBodyOffset)
	}
	return line + "\n"
}

type ErrCachedBodyEncoding struct{}

func (ErrCachedBodyEncoding) DiagnosticCode() string { return "cached_body_invalid_utf8" }
func (ErrCachedBodyEncoding) Error() string {
	return "cached body contains invalid UTF-8; view=full is available for legacy rendering, or re-ingest corrected content"
}

func (s *Service) getBoundedSource(ctx context.Context, repoID string, req GetSourceRequest, budget int) (SourceRecord, error) {
	if req.BodyOffset < 0 || req.BodyOffset > math.MaxInt-budget-utf8.UTFMax {
		return SourceRecord{}, ErrInvalidQuery{Field: "body_offset", Message: "body_offset must be non-negative and leave room for the byte budget"}
	}
	id := req.ID
	aliasType, aliasID := req.AliasType, req.AliasID
	if aliasType == "" && aliasID == "" {
		if kind, value, ok := parseRecordRef(id); ok {
			aliasType, aliasID = kind, value
		}
	}
	if aliasType != "" || aliasID != "" || id == "" {
		var err error
		id, err = s.resolveScopedStableID(ctx, repoID, "", aliasType, aliasID)
		if err != nil {
			return SourceRecord{}, err
		}
	}
	source, err := s.store.GetSourceBodyWindow(ctx, repoID, id, req.BodyOffset, budget+utf8.UTFMax)
	if err != nil {
		return SourceRecord{}, normalizeError(err, "source", id)
	}
	body := source.Body
	if req.BodyOffset > 0 && len(body) > 0 && !utf8.RuneStart(body[0]) {
		return SourceRecord{}, ErrInvalidQuery{Field: "body_offset", Message: "use next_body_offset from a prior page to start on a UTF-8 boundary"}
	}
	// Validate the bytes that a page can consume and the rune at any possible
	// continuation. Legacy cache rows may contain raw non-UTF-8 wiki bytes.
	// Do not return an offset to a malformed continuation byte. The SQL
	// lookahead gives enough bytes for a whole rune starting at the budget.
	ends := []int{0}
	for i := 0; i < len(body) && i <= budget; {
		r, size := utf8.DecodeRuneInString(body[i:])
		if r == utf8.RuneError && size == 1 {
			return SourceRecord{}, ErrCachedBodyEncoding{}
		}
		i += size
		if i < len(body) && i <= budget {
			ends = append(ends, i)
		}
	}
	source.Body = ""
	record := sourceRecord(source, nil, nil)
	setBody := func(n int) {
		record.Body = body[:n]
		record.BodyPage = &SourceBodyPage{BodyOffset: req.BodyOffset, HasMore: n < len(body), LinksOmitted: true}
		if record.BodyPage.HasMore {
			next := req.BodyOffset + n
			record.BodyPage.NextBodyOffset = &next
		}
	}
	// Try the whole body first: it may fit without the continuation fields.
	if len(body) <= budget {
		setBody(len(body))
		if fitsDetailBudget(record, budget) {
			return record, nil
		}
	}
	// In the partial case the JSON size is monotonic at rune boundaries.
	lo, hi := 0, len(ends)
	for lo+1 < hi {
		mid := lo + (hi-lo)/2
		setBody(ends[mid])
		if fitsDetailBudget(record, budget) {
			lo = mid
		} else {
			hi = mid
		}
	}
	if lo == 0 {
		return SourceRecord{}, detailBudgetError("source metadata and a body rune")
	}
	setBody(ends[lo])
	return record, nil
}

func fitsDetailBudget(value any, budget int) bool {
	data, err := json.Marshal(value)
	return err == nil && len(data) <= budget
}

func detailBudgetError(item string) error {
	return ErrInvalidQuery{Field: "max_bytes", Message: item + " cannot fit the byte budget; raise max_bytes or explicitly request view=full"}
}

func pagePRDiscussions(result PRDiscussionsResult, offset, limit, budget int) (PRDiscussionsResult, error) {
	discussions := result.Discussions
	result.Discussions = []PRDiscussion{}
	result.BodiesOmitted = true
	total := 0
	for _, discussion := range discussions {
		total += len(discussion.Comments)
	}
	updateContinuation := func(count int) {
		page := sourcePageContinuation(pageScopeCache, offset, count, offset+count < total)
		result.SourcePageContinuation = &page
	}
	updateContinuation(0)
	if !fitsDetailBudget(result, budget) {
		return PRDiscussionsResult{}, detailBudgetError("discussion page metadata")
	}
	skip, count := offset, 0
	for _, thread := range discussions {
		n := len(thread.Comments)
		if skip >= n {
			skip -= n
			continue
		}
		start := skip
		skip = 0
		fragment := thread
		fragment.CommentOffset, fragment.CachedCommentCount = &start, &n
		fragment.RootCommentID = cachedThreadRoot(thread.Comments)
		index := len(result.Discussions)
		result.Discussions = append(result.Discussions, fragment)
		for i := start; i < n; i++ {
			fragment.Comments = thread.Comments[start : i+1 : i+1]
			fragment.Partial = start != 0 || i+1 != n
			result.Discussions[index] = fragment
			updateContinuation(count + 1)
			if !fitsDetailBudget(result, budget) {
				if count == 0 {
					return PRDiscussionsResult{}, detailBudgetError("one discussion comment and its thread metadata")
				}
				if i == start {
					result.Discussions = result.Discussions[:index]
				} else {
					fragment.Comments = thread.Comments[start:i:i]
					fragment.Partial = true
					result.Discussions[index] = fragment
				}
				updateContinuation(count)
				return result, nil
			}
			count++
			if count == limit {
				return result, nil
			}
		}
	}
	return result, nil
}

// A later fragment may not include the root needed by the reply tool. Only
// expose a cached root when the group has a unique parentless comment.
func cachedThreadRoot(comments []PRReviewComment) string {
	root := ""
	for _, comment := range comments {
		if comment.ParentID != "" || comment.ID == "" {
			continue
		}
		if root != "" {
			return ""
		}
		root = comment.ID
	}
	return root
}

func (p PRDiscussionsResult) BoundedText() string {
	var out strings.Builder
	fmt.Fprintf(&out, "repo_id=%q pr=%d discussions=%d; bodies omitted: get_source by source_id\n", p.RepoID, p.Number, len(p.Discussions))
	for _, thread := range p.Discussions {
		resolved := "unknown"
		if thread.Resolved != nil {
			resolved = fmt.Sprint(*thread.Resolved)
		}
		fmt.Fprintf(&out, "thread_id=%q kind=%q resolved=%s partial=%t replyable=%t", thread.ID, thread.Kind, resolved, thread.Partial, thread.Replyable)
		if thread.Replyable {
			fmt.Fprintf(&out, " reply_discussion_id=%q", thread.ReplyDiscussionID)
		}
		if thread.RootCommentID != "" {
			fmt.Fprintf(&out, " root_comment_id=%q", thread.RootCommentID)
		}
		out.WriteByte('\n')
		for _, comment := range thread.Comments {
			fmt.Fprintf(&out, "  source_id=%q comment_id=%q parent_id=%q", comment.SourceID, comment.ID, comment.ParentID)
			if comment.BodyUnavailable {
				out.WriteString(" body_unavailable=true")
			}
			out.WriteByte('\n')
		}
	}
	out.WriteString(p.SourcePageContinuation.Text())
	return out.String()
}

// In the legacy view the call still needs source dates and full bodies.
func (s *Service) prDiscussionSource(ctx context.Context, repoID string, meta cache.PRReviewComment, bounded bool) (cache.Source, error) {
	if bounded {
		return cache.Source{}, nil
	}
	source, err := s.store.GetSourceScoped(ctx, repoID, meta.SourceID)
	if err != nil {
		return cache.Source{}, normalizeError(err, meta.SourceID, repoID)
	}
	return source, nil
}
