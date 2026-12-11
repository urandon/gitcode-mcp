package gitcode

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
)

// TopLevelCommentReader performs one parent-scoped page read without
// pagination, decode retries, or a PR discussion fallback. Absence from the
// page is not authoritative. It does not expose a new public read endpoint.
type TopLevelCommentReader interface {
	ReadIssueCommentPage(context.Context, IssueRequest) ([]Comment, error)
	ReadPRCommentPage(context.Context, PRRequest) ([]PRComment, error)
}

// CommentProviderFingerprint binds a local receipt to the actual adapter
// origin, which can differ from the cached repository binding. Do not retain
// credentials, query strings, or private coordinates in the audit.
func (c *HTTPClient) CommentProviderFingerprint() string {
	sum := sha256.Sum256([]byte(c.baseURL.Scheme + "://" + c.baseURL.Host))
	return hex.EncodeToString(sum[:])
}

func readTopLevelCommentPage[T any](ctx context.Context, c *HTTPClient, endpoint string) ([]T, error) {
	var comments []T
	body, headers, err := c.getBytesWithOptions(ctx, endpoint, url.Values{"page": {"1"}, "per_page": {"100"}}, requestOptions{noRetry: true, noRedirect: true})
	if err != nil {
		return nil, err
	}
	if err := decodeJSONResponse(endpoint, body, headers, &comments); err != nil {
		return nil, err
	}
	if len(comments) > 100 {
		return nil, ErrValidationFailed{Field: "comments", Message: "comment readback page exceeds its bound"}
	}
	return comments, nil
}

func (c *HTTPClient) ReadIssueCommentPage(ctx context.Context, req IssueRequest) ([]Comment, error) {
	if err := validateIssueRequest(req); err != nil {
		return nil, err
	}
	return readTopLevelCommentPage[Comment](ctx, c, listIssueCommentsEndpoint(req.Owner, req.Repo, req.Number))
}

func (c *HTTPClient) ReadPRCommentPage(ctx context.Context, req PRRequest) ([]PRComment, error) {
	if err := validatePRRequest(req); err != nil {
		return nil, err
	}
	return readTopLevelCommentPage[PRComment](ctx, c, listPRCommentsEndpoint(req.Owner, req.Repo, req.Number))
}

func (p liveProvider) ReadIssueCommentPage(ctx context.Context, req IssueRequest) ([]Comment, error) {
	if err := p.matrix.Preflight(ProductAreaComments); err != nil {
		return nil, err
	}
	return p.HTTPClient.ReadIssueCommentPage(ctx, req)
}

func (p liveProvider) ReadPRCommentPage(ctx context.Context, req PRRequest) ([]PRComment, error) {
	if err := p.matrix.Preflight(ProductAreaPullRequests); err != nil {
		return nil, err
	}
	return p.HTTPClient.ReadPRCommentPage(ctx, req)
}
