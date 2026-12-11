package service

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gitcode-mcp/internal/audit"
	"gitcode-mcp/internal/cache"
	"gitcode-mcp/internal/gitcode"
)

// CommentRecovery is shared by CLI and MCP. No provider text is included.
type CommentRecovery struct {
	State    string `json:"state"`
	Action   string `json:"action"`
	Evidence string `json:"evidence"`
}

const commentRecoveryInstruction = "Use write_mode=recover_only (CLI: --recover-only) with the original operation, body, key, and cache. Do not send a new comment or use a new key."

var commentReceiptID = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,128}$`)

// ConfirmedTopLevelCommentID returns only the safe receipt ID of a settled
// top-level comment. RemoteID can denote a different resource on other writes.
func (r WriteCommandResult) ConfirmedTopLevelCommentID() string {
	if (r.Command == "add-comment" || r.Command == "add-pr-comment") &&
		(r.Status == "succeeded" || r.Status == "already_applied") &&
		commentReceiptID.MatchString(r.RemoteID) {
		return r.RemoteID
	}
	return ""
}

func commentWriteFailure(entry cache.AuditTrailEntry, code, phase, state, action, evidence string, attempted *bool) ErrWriteFailure {
	if !commentReceiptID.MatchString(entry.RemoteID) {
		entry.RemoteID = ""
	}
	advice := commentRecoveryInstruction
	switch action {
	case "operator_reconcile":
		advice = "Ask the operator to inspect the original audit receipt and target on GitCode. A matching body alone is not confirmation. Do not post again or use a new key."
	case "wait_then_recover_only":
		advice = "Wait for an active submission to finish. If it was interrupted the outcome may be unknown. " + advice
	case "check_original_cache":
		advice = "Check that this is the original cache and key. This recovery call did not submit a comment. Do not assume the original attempt failed."
	case "correct_rejection":
		advice = "Correct the known rejection before explicitly submitting. Recovery-only never sends a comment."
	}
	return ErrWriteFailure{
		Code: code, RepoID: entry.RepoID, IdempotencyKey: entry.IdempotencyKey, RemoteID: entry.RemoteID,
		WritePhase: phase, MutationAttempted: attempted, Reconciliation: advice,
		CommentRecovery: &CommentRecovery{State: state, Action: action, Evidence: evidence},
	}
}

func (s *Service) commentRouteHash(route RepositoryRoute) string {
	var provider string
	if bound, ok := s.client.(interface{ CommentProviderFingerprint() string }); ok {
		provider = bound.CommentProviderFingerprint()
	}
	return hashWriteInvariant(route.Owner + "\x00" + route.Name + "\x00" + route.APIBaseURL + "\x00" + provider)
}

func (s *Service) executeTopLevelCommentWrite(ctx context.Context, command string, route RepositoryRoute, req WriteCommandRequest, base WriteCommandResult) (WriteCommandResult, error) {
	key, fingerprint := base.IdempotencyKey, base.SourceFingerprint
	lookup, err := audit.LookupIdempotency(ctx, s.store, route.RepoID, key, fingerprint)
	if err != nil {
		return WriteCommandResult{}, err
	}
	entry := audit.InProgress(route.RepoID, key, command, "", writeCommandRemoteType(command), "", fingerprint, "comment post pending", s.now().UTC())
	expected := map[string]string{
		"method": "POST", "remote_number": strconv.Itoa(req.Number), "provider": "gitcode-http",
		"provider_mode": string(gitcode.ProviderModeLive), "source_fingerprint": fingerprint,
		"idempotency_key": key, "write_phase": "post_pending", "comment_route_hash": s.commentRouteHash(route),
	}
	entry = audit.WithRequestMetadata(entry, expected)
	var failedAt *time.Time
	if lookup.Entry != nil {
		prior := *lookup.Entry
		if lookup.Conflict || prior.Operation != command || prior.PayloadHash != fingerprint {
			return WriteCommandResult{}, ErrWriteFailure{Code: "write_idempotency_conflict", RepoID: route.RepoID, IdempotencyKey: key}
		}
		if bound := prior.RequestMetadata["comment_route_hash"]; bound != "" && bound != expected["comment_route_hash"] {
			return WriteCommandResult{}, commentWriteFailure(prior, "write_ambiguous_remote", "route_mismatch", "unconfirmed", "operator_reconcile", "The receipt belongs to a different provider binding.", nil)
		}
		if lookup.Replay {
			return s.topLevelCommentResult(command, route, req, prior, true), nil
		}
		if !lookup.Retry {
			return s.recoverTopLevelComment(ctx, command, route, req, prior)
		}
		phase := prior.RequestMetadata["write_phase"]
		if prior.RequestMetadata["comment_route_hash"] == "" || phase != "pre_post" && phase != "post_rejected" {
			// Old failures did not distinguish an HTTP rejection from, for
			// example, a timeout or conflicting idempotency response.
			return WriteCommandResult{}, commentWriteFailure(prior, "write_ambiguous_remote", "legacy_receipt_unconfirmed", "unconfirmed", "operator_reconcile", "This receipt does not establish that the earlier POST was rejected.", nil)
		}
		if req.RecoverOnly {
			phase, state := "post_rejected", "rejected"
			var attempted *bool
			switch prior.RequestMetadata["write_phase"] {
			case "pre_post":
				phase, state, attempted = "pre_post", "not_attempted", new(bool)
			case "post_rejected":
				attempted = yesCommentAttempt()
			}
			return WriteCommandResult{}, commentWriteFailure(prior, prior.Message, phase, state, "correct_rejection", "The receipt records a known rejection or a pre-POST failure.", attempted)
		}
		failedAt = &prior.CreatedAt
	} else if req.RecoverOnly {
		return WriteCommandResult{}, commentWriteFailure(entry, "write_comment_receipt_missing", "receipt_not_found", "unconfirmed", "check_original_cache", "No receipt exists in the selected cache.", nil)
	}
	claimer, ok := s.store.(auditGenerationClaimStore)
	if !ok {
		return WriteCommandResult{}, commentWriteFailure(entry, "write_audit_start_failed", "pre_post", "not_attempted", "correct_rejection", "Atomic audit claiming is unavailable.", new(bool))
	}
	claimed, err := claimer.ClaimAuditEventGeneration(ctx, entry, failedAt)
	if err != nil {
		return WriteCommandResult{}, commentWriteFailure(entry, "write_audit_start_failed", "pre_post", "not_attempted", "correct_rejection", "No POST was issued by this caller.", new(bool))
	}
	if !claimed {
		// A caller that lost its observed generation must never consume the
		// new owner's failure as permission to POST.
		req.RecoverOnly = true
		return s.executeTopLevelCommentWrite(ctx, command, route, req, base)
	}
	confirmed, graph, postErr := s.callWriteAdapter(ctx, command, route, req, key)
	// Even if the caller cancelled after transport, retain the receipt using a
	// bounded local-only context. It must not be used for provider requests.
	local, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if confirmed.confirmed && commentReceiptID.MatchString(confirmed.remoteID) {
		expected["write_phase"] = "post_receipt_saved"
		if command == "add-comment" && commentReceiptID.MatchString(confirmed.parentRemoteID) {
			expected["provider_id"] = confirmed.parentRemoteID
		}
		pending := audit.WithRequestMetadata(audit.InProgress(route.RepoID, key, command, graph.Record.ID, entry.RemoteType, confirmed.remoteID, fingerprint, "comment ID retained; settlement pending", s.now().UTC()), expected)
		staged, err := claimer.TransitionAuditEventGeneration(local, pending, entry.CreatedAt, audit.StatusInProgress)
		if err != nil || !staged {
			return WriteCommandResult{}, commentWriteFailure(entry, "write_ambiguous_remote", "post_receipt_unavailable", "unconfirmed", "operator_reconcile", "The POST receipt could not be saved.", yesCommentAttempt())
		}
		pending.CreatedAt = entry.CreatedAt
		if postErr != nil {
			return WriteCommandResult{}, commentWriteFailure(pending, "write_ambiguous_remote", "post_receipt_saved", "unconfirmed", "recover_only", "The POST returned a comment ID but the requested comment could not be confirmed and published.", yesCommentAttempt())
		}
		return s.finalizeTopLevelComment(local, command, route, req, pending, confirmed, graph, false)
	}
	var phase gitcode.ErrWriteMutationPhase
	knownPhase := errors.As(postErr, &phase)
	var localValidation gitcode.ErrValidationFailed
	var noCapability gitcode.ErrUnsupportedCapability
	knownBefore := knownPhase && !phase.MutationAttempted || !knownPhase && (gitcode.IsFixtureReadOnly(postErr) || errors.As(postErr, &localValidation) || errors.As(postErr, &noCapability))
	rejected := safeTopLevelCommentFailure(postErr)
	if knownBefore || rejected {
		code := s.writeAdapterErrorCode(req.Mode, postErr)
		status := "post_rejected"
		state := "rejected"
		if knownBefore {
			status, state = "pre_post", "not_attempted"
		}
		expected["write_phase"] = status
		failed := audit.WithRequestMetadata(audit.Failure(route.RepoID, key, command, fingerprint, code, s.now().UTC()), expected)
		_, _ = claimer.TransitionAuditEventGeneration(local, failed, entry.CreatedAt, audit.StatusInProgress)
		attempted := !knownBefore
		return WriteCommandResult{}, commentWriteFailure(entry, code, status, state, "correct_rejection", "The provider did not accept this attempt.", &attempted)
	}
	expected["write_phase"] = "post_ambiguous"
	var attempted *bool
	if knownPhase {
		attempted = &phase.MutationAttempted
		expected["mutation_attempted"] = strconv.FormatBool(*attempted)
	}
	entry = audit.WithRequestMetadata(entry, expected)
	_, _ = claimer.TransitionAuditEventGeneration(local, entry, entry.CreatedAt, audit.StatusInProgress)
	return WriteCommandResult{}, commentWriteFailure(entry, "write_ambiguous_remote", "post_ambiguous", "unconfirmed", "operator_reconcile", "No POST-bound comment ID was received.", attempted)
}

func yesCommentAttempt() *bool { v := true; return &v }

func topLevelCommentReceipt[T any](result gitcode.WriteResult[T], recordID string, recordParent, number int) writeConfirmation {
	id := firstNonEmptyString(result.RemoteID, recordID)
	if !result.Confirmed || id != recordID || !commentReceiptID.MatchString(id) ||
		result.ParentIssueNumber != 0 && result.ParentIssueNumber != number || recordParent != 0 && recordParent != number {
		return writeConfirmation{}
	}
	return writeConfirmation{confirmed: true, remoteID: id, remoteNumber: number, completedAt: result.ConfirmedAt}
}

func topLevelPRComment(comment gitcode.PRComment) bool {
	return comment.ParentID == "" && comment.Path == "" && comment.Line == 0 &&
		comment.StartLine == 0 && comment.EndLine == 0 && comment.Position == 0 && comment.OriginalPosition == 0 &&
		len(comment.Positions) == 0 && !strings.EqualFold(comment.ReviewKind, "inline") && !strings.EqualFold(comment.Kind, "DiffNote")
}

// Never let an asserted provider parent move an existing identity to the
// requested issue. Repeat this before publication while holding the lease.
func (s *Service) topLevelIssueParentAgrees(ctx context.Context, repoID, sourceID string, number int, providerID string) bool {
	if sourceID == "" {
		sourceID = fallbackSourceID("issue", strconv.Itoa(number))
	}
	matchesKnownOwner := func(kind, alias string) bool {
		ident, err := s.store.ResolveAliasScoped(ctx, repoID, cache.RemoteAlias{Type: kind, ID: alias})
		return isCacheNotFound(err) || err == nil && ident.SourceID == sourceID
	}
	if !matchesKnownOwner("issue", strconv.Itoa(number)) {
		return false
	}
	if providerID == "" {
		return true
	}
	if !commentReceiptID.MatchString(providerID) || !matchesKnownOwner("gitcode_issue_id", providerID) {
		return false
	}
	aliases, err := s.store.GetIdentityMapScoped(ctx, repoID, sourceID)
	if err != nil {
		return false
	}
	hasProvider := false
	for _, alias := range aliases {
		if alias.AliasType == "gitcode_issue_id" {
			if alias.Alias == providerID {
				return true
			}
			hasProvider = true
		}
	}
	return !hasProvider
}

func findBoundComment[T any](items []T, id string, identify func(T) string) (match T, found bool, duplicate bool) {
	for _, item := range items {
		if identify(item) != id {
			continue
		}
		if found {
			return match, true, true
		}
		match, found = item, true
	}
	return match, found, false
}

func (s *Service) readBackTopLevelComment(ctx context.Context, command string, route RepositoryRoute, req WriteCommandRequest, prior cache.AuditTrailEntry) (writeConfirmation, cache.RecordGraph, string) {
	read, ok := s.client.(gitcode.TopLevelCommentReader)
	if !ok {
		return writeConfirmation{}, cache.RecordGraph{}, "Bounded provider readback is unavailable."
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	now := s.now().UTC()
	const unavailable = "The provider readback could not be completed."
	const notSeen = "The saved comment ID is not visible in the bounded parent page; this does not prove absence."
	const mismatch = "The saved comment ID did not uniquely match the expected parent, kind, and body."
	var confirmed writeConfirmation
	var graph cache.RecordGraph
	var err error
	if command == "add-comment" {
		items, readErr := read.ReadIssueCommentPage(ctx, gitcode.IssueRequest{Owner: route.Owner, Repo: route.Name, Number: req.Number})
		if readErr != nil {
			return confirmed, graph, unavailable
		}
		c, found, duplicate := findBoundComment(items, prior.RemoteID, func(c gitcode.Comment) string { return c.ID })
		parent := prior.RequestMetadata["provider_id"]
		if !found {
			return confirmed, graph, notSeen
		}
		providerParent := firstNonEmptyString(parent, c.IssueID)
		if duplicate || c.Body != req.Body || c.IssueNumber != 0 && c.IssueNumber != req.Number || parent != "" && c.IssueID != "" && c.IssueID != parent ||
			!s.topLevelIssueParentAgrees(ctx, route.RepoID, req.IssueID, req.Number, providerParent) {
			return confirmed, graph, mismatch
		}
		r := gitcode.WriteResult[gitcode.Comment]{Record: c, Confirmed: true, RemoteID: prior.RemoteID, ParentIssueNumber: req.Number, ParentIssueID: providerParent, ConfirmedAt: now}
		confirmed, graph, err = s.commentWriteGraph(ctx, route.RepoID, req.Number, req.IssueID, c, r, now)
	} else {
		items, readErr := read.ReadPRCommentPage(ctx, gitcode.PRRequest{Owner: route.Owner, Repo: route.Name, Number: req.Number})
		if readErr != nil {
			return confirmed, graph, unavailable
		}
		c, found, duplicate := findBoundComment(items, prior.RemoteID, func(c gitcode.PRComment) string { return c.ID })
		if !found {
			return confirmed, graph, notSeen
		}
		if duplicate || c.Body != req.Body || c.PRNumber != 0 && c.PRNumber != req.Number || !topLevelPRComment(c) {
			return confirmed, graph, mismatch
		}
		r := gitcode.WriteResult[gitcode.PRComment]{Record: c, Confirmed: true, RemoteID: prior.RemoteID, ParentIssueNumber: req.Number, ConfirmedAt: now}
		confirmed, graph, err = s.prCommentWriteGraph(ctx, route.RepoID, req.Number, c, r, now)
	}
	if err != nil || ctx.Err() != nil {
		return writeConfirmation{}, cache.RecordGraph{}, "The readback could not be prepared for cache publication."
	}
	return confirmed, graph, ""
}

func (s *Service) topLevelCommentResult(command string, route RepositoryRoute, req WriteCommandRequest, entry cache.AuditTrailEntry, replay bool) WriteCommandResult {
	result := replayWriteResult(command, req, entry, entry.PayloadHash, s.now().UTC())
	if !replay {
		result.Status, result.Replayed = "succeeded", false
	}
	applyWriteCommentTarget(&result, command, req, route)
	return result
}

func (s *Service) recoverTopLevelComment(ctx context.Context, command string, route RepositoryRoute, req WriteCommandRequest, prior cache.AuditTrailEntry) (WriteCommandResult, error) {
	meta := prior.RequestMetadata
	if prior.Status == audit.StatusInProgress && (meta["write_phase"] == "" || meta["write_phase"] == "post_pending") {
		return WriteCommandResult{}, commentWriteFailure(prior, "write_idempotency_in_progress", "post_pending", "pending", "wait_then_recover_only", "The claim has not recorded a terminal POST response.", nil)
	}
	if meta["write_phase"] != "post_receipt_saved" || !commentReceiptID.MatchString(prior.RemoteID) ||
		meta["comment_route_hash"] != s.commentRouteHash(route) || meta["remote_number"] != strconv.Itoa(req.Number) ||
		prior.RemoteType != writeCommandRemoteType(command) {
		var attempted *bool
		if meta["mutation_attempted"] == "true" {
			attempted = yesCommentAttempt()
		}
		return WriteCommandResult{}, commentWriteFailure(prior, "write_ambiguous_remote", "post_ambiguous", "unconfirmed", "operator_reconcile", "No trusted POST-bound ID for this route and parent is available.", attempted)
	}
	confirmed, graph, evidence := s.readBackTopLevelComment(ctx, command, route, req, prior)
	if evidence != "" {
		return WriteCommandResult{}, commentWriteFailure(prior, "write_ambiguous_readback_failed", "readback_unconfirmed", "unconfirmed", "recover_only", evidence, yesCommentAttempt())
	}
	return s.finalizeTopLevelComment(ctx, command, route, req, prior, confirmed, graph, true)
}

func (s *Service) finalizeTopLevelComment(ctx context.Context, command string, route RepositoryRoute, req WriteCommandRequest, pending cache.AuditTrailEntry, confirmed writeConfirmation, graph cache.RecordGraph, recovered bool) (WriteCommandResult, error) {
	fail := func() (WriteCommandResult, error) {
		return WriteCommandResult{}, commentWriteFailure(pending, "write_partial_cache_refresh_failed", "post_receipt_saved", "confirmed", "recover_only", "The comment was confirmed but cache publication remains pending.", yesCommentAttempt())
	}
	lease, err := s.store.AcquireWriter(ctx, cache.WriterRequest{Operation: "comment-recovery", RepoID: route.RepoID, LockPath: s.lockPath})
	if err != nil {
		return fail()
	}
	defer s.store.ReleaseWriter(context.Background(), lease)
	current, err := s.store.GetAuditEventByKey(ctx, pending.RepoID, pending.IdempotencyKey)
	if err != nil || current == nil || !current.CreatedAt.Equal(pending.CreatedAt) || current.PayloadHash != pending.PayloadHash || current.RemoteID != pending.RemoteID {
		return fail()
	}
	if current.Status == audit.StatusSucceeded {
		return s.topLevelCommentResult(command, route, req, *current, true), nil
	}
	if current.Status != audit.StatusInProgress || current.RequestMetadata["write_phase"] != "post_receipt_saved" {
		return fail()
	}
	// An issue-comment graph carries its parent. Refresh the parent from the
	// cache inside the writer lease rather than publishing an older copy.
	if command == "add-comment" {
		if !s.topLevelIssueParentAgrees(ctx, route.RepoID, graph.Record.ID, req.Number, pending.RequestMetadata["provider_id"]) {
			return WriteCommandResult{}, commentWriteFailure(pending, "write_ambiguous_readback_failed", "parent_mismatch", "unconfirmed", "operator_reconcile", "The receipt conflicts with the selected cached issue.", yesCommentAttempt())
		}
		for _, identity := range graph.Identities {
			if identity.AliasType == "gitcode_issue_id" && !s.topLevelIssueParentAgrees(ctx, route.RepoID, graph.Record.ID, req.Number, identity.Alias) {
				return WriteCommandResult{}, commentWriteFailure(pending, "write_ambiguous_readback_failed", "parent_mismatch", "unconfirmed", "operator_reconcile", "The provider parent conflicts with the selected cached issue.", yesCommentAttempt())
			}
		}
		if parent, err := s.store.GetRecord(ctx, graph.Record.RepoID, graph.Record.ID); err == nil {
			graph.Record = parent
		} else if !isCacheNotFound(err) {
			return fail()
		}
	}
	if err := s.store.UpsertRecordGraph(ctx, graph); err != nil {
		return fail()
	}
	if err := s.refreshIssueCommentWriteCache(ctx, command, graph); err != nil {
		return fail()
	}
	metadata := cloneStringMap(pending.RequestMetadata)
	if !commentReceiptID.MatchString(confirmed.parentRemoteID) {
		confirmed.parentRemoteID = ""
	}
	for k, v := range writeAuditMetadata(command, pending.IdempotencyKey, pending.PayloadHash, graph.Record.RemoteType, confirmed) {
		if k != "remote_type" {
			metadata[k] = v
		}
	}
	metadata["write_phase"] = "confirmed"
	message := "comment confirmed by POST with audit and cache refresh"
	if recovered {
		message = "comment confirmed by POST-bound ID readback with audit and cache refresh"
	}
	complete := audit.WithRequestMetadata(audit.Success(pending.RepoID, pending.IdempotencyKey, command, graph.Record.ID, graph.Record.RemoteType, pending.RemoteID, pending.PayloadHash, message, s.now().UTC()), metadata)
	claimer := s.store.(auditGenerationClaimStore)
	settled, err := claimer.TransitionAuditEventGeneration(ctx, complete, pending.CreatedAt, audit.StatusInProgress)
	if err != nil || !settled {
		return fail()
	}
	result := s.topLevelCommentResult(command, route, req, complete, false)
	result.Replayed = recovered
	result.Evidence, result.RemoteRevision = message, confirmed.remoteRevision
	return result, nil
}
