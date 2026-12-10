package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gitcode-mcp/internal/diagnostics"
)

const DefaultForegroundSyncPerPage = 100
const DefaultForegroundSyncTimeout = 30 * time.Second

// ForegroundSyncRequest defines public CLI/MCP collection omission semantics.
// Explicit coverage bounds keep their historical meaning. A preview additionally
// limits actual list traffic so cached-prefix scans cannot turn it into backfill.
func ForegroundSyncRequest(repoID, key string, maxPages, maxRecords, perPage int) (BulkSyncRequest, error) {
	if maxPages < 0 || maxRecords < 0 || perPage < 0 || perPage > 100 {
		return BulkSyncRequest{}, ErrInvalidQuery{Field: "bounds", Message: "max_pages and max_records must be non-negative; per_page must be between 1 and 100 when supplied"}
	}
	if perPage == 0 {
		perPage = DefaultForegroundSyncPerPage
	}
	if maxPages > int(^uint(0)>>1)/perPage {
		return BulkSyncRequest{}, ErrInvalidQuery{Field: "max_pages", Message: "max_pages times per_page exceeds the supported work bound"}
	}
	bounds := &SyncBounds{MaxPages: maxPages, MaxRecords: maxRecords}
	if maxPages == 0 && maxRecords == 0 {
		bounds.MaxPages, bounds.MaxRecords, bounds.MaxListPages = 1, perPage, 1
	}
	return BulkSyncRequest{RepoID: repoID, IdempotencyKey: strings.TrimSpace(key), PerPage: perPage, Bounds: bounds}, nil
}

// ForegroundSyncContext preserves an explicit caller budget; bare stdio/API
// callers receive the same finite operation default as the CLI entrypoint.
func ForegroundSyncContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, DefaultForegroundSyncTimeout)
}

// ForegroundSyncWork separates requested limits, the scope of traversal
// evidence, and actual adapter transport attempts. A list page is not a
// RoundTrip; a retry or failed attempt might not produce any page at all.
type ForegroundSyncWork struct {
	Mode             string   `json:"mode"`
	PerPage          int      `json:"per_page"`
	MaxPages         int      `json:"max_pages"`
	MaxRecords       int      `json:"max_records"`
	IssuePRListPages int      `json:"issue_pr_list_page_limit,omitempty"`
	CoverageScope    string   `json:"coverage_scope"`
	TraversalStatus  string   `json:"traversal_status,omitempty"`
	StopReason       string   `json:"stop_reason,omitempty"`
	NextAction       string   `json:"next_action,omitempty"`
	Collections      []string `json:"collections"`
	PagesListed      int      `json:"pages_listed"`
	RecordsListed    int      `json:"records_listed"`
	SuccessCount     int      `json:"success_count"`
	FailureCount     int      `json:"failure_count"`
	diagnostics.ForegroundHTTPCounts
}

func CollectForegroundSyncWork(ctx context.Context, req BulkSyncRequest, collections []string) (context.Context, func(*SyncResourcesResult, error) *ForegroundSyncWork) {
	ctx, witness := diagnostics.WithForegroundHTTPWitness(ctx)
	work := ForegroundSyncWork{Mode: "explicit_bounds", PerPage: req.PerPage, CoverageScope: "selected_traversal", Collections: append([]string{}, collections...)}
	if bounds := req.Bounds; bounds != nil {
		work.MaxPages, work.MaxRecords, work.IssuePRListPages = bounds.MaxPages, bounds.MaxRecords, bounds.MaxListPages
		if bounds.MaxListPages > 0 {
			work.Mode = "preview"
		}
	}
	return ctx, func(result *SyncResourcesResult, syncErr error) *ForegroundSyncWork {
		out := work
		out.ForegroundHTTPCounts = witness.Counts()
		if result != nil {
			out.TraversalStatus, out.StopReason = result.TraversalStatus, result.StopReason
			out.PagesListed, out.RecordsListed = result.PagesListed, result.RecordsListed
			out.SuccessCount, out.FailureCount = result.SuccessCount, max(result.FailureCount, len(result.Failures))
			switch result.TraversalStatus {
			case "bounded":
				out.NextAction = "restart_same_selection_from_head_with_explicit_bounds"
			case "", "complete":
			default:
				out.NextAction = "inspect_stop_and_failures_before_retry"
			}
		}
		var partial *PartialSyncError
		if errors.As(syncErr, &partial) && partial != nil {
			out.SuccessCount = max(out.SuccessCount, partial.SuccessCount)
			out.FailureCount = max(out.FailureCount, partial.FailureCount, len(partial.Errors))
		}
		if syncErr != nil || out.FailureCount > 0 {
			out.NextAction = "inspect_stop_and_failures_before_retry"
		}
		return &out
	}
}

func (w *ForegroundSyncWork) Text() string {
	if w == nil {
		return ""
	}
	text := fmt.Sprintf("sync_work=%s per_page=%d max_pages=%d max_records=%d list_http_attempts=%d parent_comments_http_attempts=%d other_http_attempts=%d pages_listed=%d records_listed=%d success_count=%d failure_count=%d coverage_scope=%s",
		w.Mode, w.PerPage, w.MaxPages, w.MaxRecords, w.ListHTTPAttempts, w.ParentCommentsHTTPAttempts, w.OtherHTTPAttempts, w.PagesListed, w.RecordsListed, w.SuccessCount, w.FailureCount, w.CoverageScope)
	if w.IssuePRListPages > 0 {
		text += fmt.Sprintf(" issue_pr_list_page_limit=%d", w.IssuePRListPages)
	}
	if w.TraversalStatus != "" {
		text += " traversal_status=" + w.TraversalStatus
	}
	if w.StopReason != "" {
		text += " stop_reason=" + w.StopReason
	}
	if w.NextAction != "" {
		text += " next_action=" + w.NextAction
	}
	if len(w.Collections) > 0 {
		text += " selection=" + strings.Join(w.Collections, ",")
	}
	return text
}

// MergeSyncTraversal retains bounded/partial evidence when a transport combines
// collections. A complete sibling must never erase an unfinished collection.
func MergeSyncTraversal(dst, src *SyncResourcesResult, operationErrors ...error) {
	if dst == nil {
		return
	}
	var operationErr error
	for _, err := range operationErrors {
		if err != nil {
			operationErr = err
			break
		}
	}
	if src == nil {
		if operationErr == nil {
			return
		}
		src = &SyncResourcesResult{}
	}
	// Coverage fields alone cannot prove success: early errors may return no
	// result, and older collection implementations may leave a complete marker
	// beside resource failures. Do not mutate the caller's resource receipt.
	coverage := *src
	if (coverage.TraversalStatus == "" || coverage.TraversalStatus == "complete") && (operationErr != nil || src.FailureCount > 0 || len(src.Failures) > 0) {
		coverage.TraversalStatus, coverage.StopReason = "partial", "sync_error"
		var partial *PartialSyncError
		if errors.As(operationErr, &partial) {
			switch partial.Diagnostic {
			case SyncDiagnosticCancelled:
				coverage.TraversalStatus, coverage.StopReason = "cancelled", "cancelled"
			case SyncDiagnosticTimeout:
				coverage.TraversalStatus, coverage.StopReason = "timeout", "timeout"
			}
		}
	}
	src = &coverage
	dst.PagesListed += src.PagesListed
	dst.RecordsListed += src.RecordsListed
	dst.SkippedByWatermark += src.SkippedByWatermark
	merge := func(dst *string, value string) {
		if value == "" {
			return
		}
		if *dst == "" {
			*dst = value
		} else if *dst != value {
			*dst = "mixed"
		}
	}
	merge(&dst.StopReason, src.StopReason)
	merge(&dst.Ordering, src.Ordering)
	merge(&dst.TraversalStatus, src.TraversalStatus)
	merge(&dst.WatermarkStatus, src.WatermarkStatus)
	merge(&dst.WatermarkReason, src.WatermarkReason)
}

func SyncContinuation(result *SyncResourcesResult) string {
	if result == nil || result.TraversalStatus == "" || result.TraversalStatus == "complete" {
		return ""
	}
	return "inspect_status_then_restart_from_head_with_explicit_bounds_or_use_maintenance"
}
