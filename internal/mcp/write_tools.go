package mcp

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gitcode-mcp/internal/capability"
	"gitcode-mcp/internal/feedback"
	"gitcode-mcp/internal/service"
)

type feedbackToolArgs struct {
	feedback.Draft
	PreparedDraft  json.RawMessage `json:"draft,omitempty"`
	WriteMode      string          `json:"write_mode,omitempty"`
	IdempotencyKey string          `json:"idempotency_key,omitempty"`
}

type writeToolArgs struct {
	RepoID         string   `json:"repo_id"`
	WriteMode      string   `json:"write_mode"`
	IdempotencyKey string   `json:"idempotency_key,omitempty"`
	ID             string   `json:"id,omitempty"`
	IssueID        string   `json:"issue_id,omitempty"`
	MirrorID       string   `json:"mirror_id,omitempty"`
	After          string   `json:"after,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
	Number         int      `json:"number,omitempty"`
	PRNumber       int      `json:"pr_number,omitempty"`
	IssueNumber    int      `json:"issue_number,omitempty"`
	CommentID      string   `json:"comment_id,omitempty"`
	DiscussionID   string   `json:"discussion_id,omitempty"`
	ParentID       string   `json:"parent_comment_id,omitempty"`
	Slug           string   `json:"slug,omitempty"`
	Path           string   `json:"path,omitempty"`
	Sha            string   `json:"sha,omitempty"`
	Line           int      `json:"line,omitempty"`
	StartLine      int      `json:"start_line,omitempty"`
	EndLine        int      `json:"end_line,omitempty"`
	Position       int      `json:"position,omitempty"`
	Title          string   `json:"title,omitempty"`
	Body           string   `json:"body,omitempty"`
	Description    string   `json:"description,omitempty"`
	DueOn          string   `json:"due_on,omitempty"`
	Milestone      string   `json:"milestone,omitempty"`
	ClearMilestone bool     `json:"clear_milestone,omitempty"`
	Head           string   `json:"head,omitempty"`
	Base           string   `json:"base,omitempty"`
	State          string   `json:"state,omitempty"`
	PerPage        int      `json:"per_page,omitempty"`
	Label          string   `json:"label,omitempty"`
	Name           string   `json:"name,omitempty"`
	Color          string   `json:"color,omitempty"`
	Labels         []string `json:"labels,omitempty"`
	Strategy       string   `json:"strategy,omitempty"`
}

func writeToolDefinition(cap capability.Capability) toolDefinition {
	description := cap.Description
	if cap.ID == "add_issue_comment" || cap.ID == "add_pr_comment" {
		description += " If a submission response is uncertain, use write_mode=recover_only with the original key, body, parent and cache. Recovery never sends a POST."
	}
	return toolDefinition{
		Name:        cap.MCPName,
		Description: description,
		InputSchema: writeToolInputSchema(cap.ID),
	}
}

func writeToolInputSchema(id string) inputSchema {
	switch id {
	case "get_repo_metadata", "list_repo_labels":
		return inputSchema{Type: "object", Properties: map[string]schemaProp{"repo_id": {Type: "string", MinLength: 1, Description: "Configured repository identity; this is an explicit live read."}}, Required: []string{"repo_id"}}
	case "create_repo_label":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"name": {Type: "string", MinLength: 1, Description: "Exact standalone label name, no issue assignment."}, "color": {Type: "string", Description: "#RRGGBB color."}, "idempotency_key": {Type: "string", MinLength: 1, Description: "Required caller key; preserve it for GET-only recovery."}}), Required: []string{"repo_id", "write_mode", "name", "color", "idempotency_key"}}
	case "feedback_status":
		return inputSchema{Type: "object", Properties: map[string]schemaProp{}}
	case "prepare_feedback":
		return feedbackInputSchema(false)
	case "submit_feedback":
		return feedbackInputSchema(true)
	case "create_issue":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"title": {Type: "string", Description: "Issue title.", MinLength: 1}, "body": {Type: "string", Description: "Issue body."}, "labels": {Type: "array", Description: "Issue labels."}, "milestone": {Type: "string", Description: "Milestone remote id, stable MILESTONE-id, or exact title.", MinLength: 1}}), Required: []string{"repo_id", "write_mode", "title"}}
	case "add_issue_comment":
		return inputSchema{Type: "object", Properties: commentWriteSchemaProps(map[string]schemaProp{"number": issueNumberSchemaProp(), "issue_id": issueIDSchemaProp(), "body": {Type: "string", Description: "Comment body.", MinLength: 1}}), Required: []string{"repo_id", "write_mode", "body"}}
	case "update_issue_comment":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"comment_id": {Type: "string", Description: "Issue comment id.", MinLength: 1}, "number": issueNumberSchemaProp(), "issue_id": issueIDSchemaProp(), "body": {Type: "string", Description: "Updated comment body.", MinLength: 1}}), Required: []string{"repo_id", "write_mode", "comment_id", "body"}}
	case "update_issue":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"number": issueNumberSchemaProp(), "issue_id": issueIDSchemaProp(), "title": {Type: "string", Description: "Issue title."}, "body": {Type: "string", Description: "Issue body."}, "state": {Type: "string", Description: "Issue state.", Enum: []string{"open", "closed"}}, "labels": {Type: "array", Description: "Issue labels."}, "milestone": {Type: "string", Description: "Milestone remote id, stable MILESTONE-id, or exact title.", MinLength: 1}, "clear_milestone": {Type: "boolean", Description: "Clear the issue milestone; conflicts with milestone.", Default: false}}), Required: []string{"repo_id", "write_mode"}}
	case "create_pr":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"title": {Type: "string", Description: "Pull request title.", MinLength: 1}, "body": {Type: "string", Description: "Pull request body."}, "head": {Type: "string", Description: "Source branch.", MinLength: 1}, "base": {Type: "string", Description: "Target branch.", MinLength: 1}}), Required: []string{"repo_id", "write_mode", "title", "head", "base"}}
	case "update_pr":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"number": {Type: "integer", Description: "Pull request number.", Minimum: float64Ptr(1)}, "title": {Type: "string", Description: "Pull request title."}, "body": {Type: "string", Description: "Pull request body."}, "state": {Type: "string", Description: "Pull request state."}}), Required: []string{"repo_id", "write_mode", "number"}}
	case "merge_pr":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{
			"number":          {Type: "integer", Description: "Repository-local pull request number, not provider id.", Minimum: float64Ptr(1)},
			"sha":             {Type: "string", Description: "Required full expected source head SHA (40 or 64 hexadecimal characters), not a branch or short SHA.", MinLength: 40},
			"strategy":        {Type: "string", Description: "Merge strategy; provider protections remain authoritative.", Enum: []string{"merge", "squash", "rebase"}, Default: "merge"},
			"idempotency_key": {Type: "string", Description: "Required caller key; preserve the same key and arguments for GET-only recovery after ambiguity.", MinLength: 1},
		}), Required: []string{"repo_id", "write_mode", "number", "sha", "idempotency_key"}}
	case "list_milestones":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"state": {Type: "string", Description: "Milestone state filter.", Enum: []string{"open", "closed"}}, "per_page": {Type: "integer", Description: "Records per page.", Minimum: float64Ptr(1), Maximum: float64Ptr(100)}}), Required: []string{"repo_id"}}
	case "list_push_remote_mirrors":
		return inputSchema{Type: "object", Properties: writeSchemaProps(nil), Required: []string{"repo_id"}}
	case "trigger_push_remote_mirror":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"mirror_id": {Type: "string", Description: "Configured push mirror id; optional only when exactly one mirror exists."}}), Required: []string{"repo_id", "write_mode", "idempotency_key"}}
	case "wait_push_remote_mirror":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"mirror_id": {Type: "string", Description: "Configured push mirror id; optional only when exactly one mirror exists."}, "after": {Type: "string", Description: "RFC3339 freshness barrier for terminal status."}, "timeout_seconds": {Type: "integer", Description: "Polling timeout in seconds.", Minimum: float64Ptr(1), Maximum: float64Ptr(600)}}), Required: []string{"repo_id"}}
	case "create_milestone":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"title": {Type: "string", Description: "Milestone title.", MinLength: 1}, "description": {Type: "string", Description: "Maximum 2000 UTF-16 code units; supplementary characters count as two."}, "due_on": {Type: "string", Description: "Due date YYYY-MM-DD.", MinLength: 1}, "state": {Type: "string", Description: "Creation is open only; close with a subsequent explicit update.", Enum: []string{"open"}}}), Required: []string{"repo_id", "write_mode", "title", "due_on"}}
	case "update_milestone":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"milestone": {Type: "string", Description: "Milestone id or exact title.", MinLength: 1}, "title": {Type: "string", Description: "Required for every update; supply current title to preserve it.", MinLength: 1}, "description": {Type: "string", Description: "Maximum 2000 UTF-16 code units; supplementary characters count as two. Omitted/empty means preserve."}, "due_on": {Type: "string", Description: "Required due date YYYY-MM-DD; supply current date to preserve it.", MinLength: 1}, "state": {Type: "string", Description: "Updated milestone state.", Enum: []string{"open", "closed"}}}), Required: []string{"repo_id", "write_mode", "milestone", "title", "due_on"}}
	case "set_issue_milestone":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"number": issueNumberSchemaProp(), "issue_id": issueIDSchemaProp(), "milestone": {Type: "string", Description: "Milestone id or exact title.", MinLength: 1}}), Required: []string{"repo_id", "write_mode", "milestone"}}
	case "clear_issue_milestone":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"number": issueNumberSchemaProp(), "issue_id": issueIDSchemaProp()}), Required: []string{"repo_id", "write_mode"}}
	case "add_pr_comment":
		return inputSchema{Type: "object", Properties: commentWriteSchemaProps(map[string]schemaProp{"number": {Type: "integer", Description: "Pull request number.", Minimum: float64Ptr(1)}, "body": {Type: "string", Description: "Comment body.", MinLength: 1}}), Required: []string{"repo_id", "write_mode", "number", "body"}}
	case "add_pr_review_comment":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"number": {Type: "integer", Description: "Pull request number.", Minimum: float64Ptr(1)}, "body": {Type: "string", Description: "Comment body.", MinLength: 1}, "path": {Type: "string", Description: "Changed file path.", MinLength: 1}, "line": {Type: "integer", Description: "Required 1-based current-side file line; the adapter derives GitCode provider coordinates.", Minimum: float64Ptr(1)}, "position": {Type: "integer", Description: "Deprecated file-line alias, not a diff-hunk offset; omit it or make it equal line.", Minimum: float64Ptr(1)}, "start_line": {Type: "integer", Description: "Optional range start line; must be at or before line.", Minimum: float64Ptr(1)}, "end_line": {Type: "integer", Description: "Optional range end line; must equal the anchor line.", Minimum: float64Ptr(1)}}), Required: []string{"repo_id", "write_mode", "number", "body", "path", "line"}}
	case "reply_pr_review_comment":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"number": {Type: "integer", Description: "Pull request number.", Minimum: float64Ptr(1)}, "discussion_id": {Type: "string", Description: "Use reply_discussion_id returned by list_pr_discussions; a synthetic comment:<root-id> is resolved by live refresh or rejected without posting.", MinLength: 1}, "parent_comment_id": {Type: "string", Description: "Parent/root review comment id.", MinLength: 1}, "body": {Type: "string", Description: "Reply body.", MinLength: 1}}), Required: []string{"repo_id", "write_mode", "number", "discussion_id", "parent_comment_id", "body"}}
	case "link_pr_issue":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"pr_number": {Type: "integer", Description: "Pull request number.", Minimum: float64Ptr(1)}, "issue_number": issueNumberSchemaProp(), "issue_id": issueIDSchemaProp(), "strategy": {Type: "string", Description: "Link strategy.", Enum: []string{"auto", "description_fallback"}, Default: "auto"}}), Required: []string{"repo_id", "write_mode", "pr_number"}}
	case "create_page":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"path": {Type: "string", Description: "Wiki page path."}, "slug": {Type: "string", Description: "Wiki page slug."}, "title": {Type: "string", Description: "Wiki page title."}, "body": {Type: "string", Description: "Wiki page body.", MinLength: 1}}), Required: []string{"repo_id", "write_mode", "body"}}
	case "update_page":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"id": {Type: "string", Description: "Wiki page id."}, "path": {Type: "string", Description: "Wiki page path."}, "slug": {Type: "string", Description: "Wiki page slug."}, "title": {Type: "string", Description: "Updated wiki page title."}, "body": {Type: "string", Description: "Updated wiki page body."}, "sha": {Type: "string", Description: "Expected wiki page sha/revision."}}), Required: []string{"repo_id", "write_mode"}}
	case "delete_page":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"id": {Type: "string", Description: "Wiki page id."}, "path": {Type: "string", Description: "Wiki page path."}, "slug": {Type: "string", Description: "Wiki page slug."}, "sha": {Type: "string", Description: "Expected wiki page sha/revision."}}), Required: []string{"repo_id", "write_mode"}}
	case "add_label":
		return inputSchema{Type: "object", Properties: writeSchemaProps(map[string]schemaProp{"number": issueNumberSchemaProp(), "issue_id": issueIDSchemaProp(), "id": {Type: "string", Description: "Deprecated issue stable-id selector; prefer issue_id."}, "label": {Type: "string", Description: "Label to add.", MinLength: 1}}), Required: []string{"repo_id", "write_mode", "label"}}
	default:
		return inputSchema{Type: "object", Properties: writeSchemaProps(nil), Required: []string{"repo_id", "write_mode"}}
	}
}

func issueNumberSchemaProp() schemaProp {
	return schemaProp{Type: "integer", Description: "Repository-local GitCode issue number; never use a provider id or stable source id here.", Minimum: float64Ptr(1)}
}

func issueIDSchemaProp() schemaProp {
	return schemaProp{Type: "string", Description: "Stable source id or known cached issue alias, for example ISSUE-76, issue:76, or gitcode_issue_id:ID.", MinLength: 1}
}

func feedbackInputSchema(submit bool) inputSchema {
	props := map[string]schemaProp{
		"summary":            {Type: "string", Description: "Concise, searchable product friction; do not write only 'failed' or 'does not work', and do not include a prompt or transcript.", MinLength: 1},
		"category":           {Type: "string", Description: "Feedback category.", Enum: []string{"bug", "feature_gap", "ux_friction", "diagnostics", "docs", "performance", "other"}},
		"surface":            {Type: "string", Description: "Affected product surface.", Enum: []string{"mcp", "cli", "daemon", "cache", "sync", "rag", "gitcode_adapter", "setup", "other"}},
		"reporter_type":      {Type: "string", Description: "Reporter type.", Enum: []string{"agent", "human", "mixed"}},
		"goal":               {Type: "string", Description: "The user or agent goal that the affected workflow was meant to accomplish. Preparation asks a targeted follow-up when omitted.", MinLength: 1},
		"circumstances":      {Type: "string", Description: "Concrete circumstances: workflow stage, operating mode, relevant prior state, and trigger. Do not infer facts that were not observed.", MinLength: 1},
		"observed":           {Type: "string", Description: "What reproducibly happened, including a stable error or state transition when available; concise facts only.", MinLength: 1},
		"expected":           {Type: "string", Description: "What should have happened.", MinLength: 1},
		"impact":             {Type: "string", Description: "User or agent workflow impact.", MinLength: 1},
		"reproduction_steps": {Type: "array", Description: "Bounded reproduction steps without secrets or raw payloads.", Items: &schemaProp{Type: "string", MinLength: 1}},
		"fallback_used":      {Type: "string", Description: "CLI, browser, live API, or human fallback used; explicitly state when no fallback was available."},
		"workaround":         {Type: "string", Description: "Optional safe workaround."},
		"related_task":       {Type: "string", Description: "Optional public-safe task/PR reference."},
		"acceptance_signal":  {Type: "string", Description: "Specific observable result that would prove the feedback is addressed."},
		"proposal":           {Type: "string", Description: "Optional implementation-neutral proposal."},
		"evidence":           {Type: "array", Description: "Sanitized bounded facts only; raw prompts, transcripts, environment dumps, private paths, credentials, cookies, and API bodies are rejected or redacted.", Items: &schemaProp{Type: "string", MinLength: 1}},
		"tool_name":          {Type: "string", Description: "Affected MCP tool or CLI command."},
		"error_code":         {Type: "string", Description: "Structured error code when available."},
		"failure_class":      {Type: "string", Description: "Structured failure class when available."},
		"correlation_id":     {Type: "string", Description: "Sanitized correlation/request id."},
		"job_id":             {Type: "string", Description: "Sanitized daemon job id."},
		"duplicate_override": {Type: "string", Description: "Use create only after reviewing likely duplicate candidates and confirming this report is distinct.", Enum: []string{"create"}},
	}
	required := []string{"summary", "category", "surface", "reporter_type", "observed", "expected", "impact"}
	if submit {
		reproduction := props["reproduction_steps"]
		reproduction.MinItems = 1
		props["reproduction_steps"] = reproduction
		props["write_mode"] = schemaProp{Type: "string", Description: "Required live external-write intent.", Enum: []string{"live"}}
		props["idempotency_key"] = schemaProp{Type: "string", Description: "Caller-provided idempotency key.", MinLength: 1}
		required = append(required, "goal", "circumstances", "reproduction_steps", "fallback_used", "acceptance_signal")
		draftProps := make(map[string]schemaProp, len(props))
		for key, prop := range props {
			if key != "write_mode" && key != "idempotency_key" {
				draftProps[key] = prop
			}
		}
		strict := false
		props["draft"] = schemaProp{Type: "object", Properties: draftProps, Required: required, AdditionalProperties: &strict, Description: "Copy the whole sanitized draft returned by prepare_feedback. Data only: submission revalidates context, redaction, readiness and duplicates. Do not mix with flat report fields."}
		return inputSchema{Type: "object", Properties: props, Required: []string{"write_mode", "idempotency_key"}, OneOf: []inputSchema{{Type: "object", Properties: map[string]schemaProp{}, Required: []string{"draft"}}, {Type: "object", Properties: map[string]schemaProp{}, Required: required}}}
	}
	return inputSchema{Type: "object", Properties: props, Required: required}
}

func (s *Server) writeToolHandler(cap capability.Capability) toolHandler {
	switch cap.ID {
	case "get_repo_metadata":
		return s.callGetRepositoryMetadata
	case "list_repo_labels":
		return s.callListRepositoryLabels
	case "create_repo_label":
		return s.callCreateRepositoryLabel
	case "feedback_status":
		return s.callFeedbackStatus
	case "prepare_feedback":
		return s.callPrepareFeedback
	case "submit_feedback":
		return s.callSubmitFeedback
	case "create_issue":
		return s.callCreateIssue
	case "add_issue_comment":
		return s.callAddIssueComment
	case "update_issue_comment":
		return s.callUpdateIssueComment
	case "update_issue":
		return s.callUpdateIssue
	case "create_pr":
		return s.callCreatePR
	case "update_pr":
		return s.callUpdatePR
	case "merge_pr":
		return s.callMergePR
	case "list_milestones":
		return s.callListMilestones
	case "list_push_remote_mirrors":
		return s.callListPushRemoteMirrors
	case "trigger_push_remote_mirror":
		return s.callTriggerPushRemoteMirror
	case "wait_push_remote_mirror":
		return s.callWaitPushRemoteMirror
	case "create_milestone":
		return s.callCreateMilestone
	case "update_milestone":
		return s.callUpdateMilestone
	case "set_issue_milestone":
		return s.callSetIssueMilestone
	case "clear_issue_milestone":
		return s.callClearIssueMilestone
	case "add_pr_comment":
		return s.callAddPRComment
	case "add_pr_review_comment":
		return s.callAddPRReviewComment
	case "reply_pr_review_comment":
		return s.callReplyPRReviewComment
	case "link_pr_issue":
		return s.callLinkPRIssue
	case "create_page":
		return s.callCreatePage
	case "update_page":
		return s.callUpdatePage
	case "delete_page":
		return s.callDeletePage
	case "add_label":
		return s.callAddLabel
	default:
		return func(_ context.Context, id *json.RawMessage, _ json.RawMessage) {
			s.writeError(id, -32601, "Method not found", &errorData{Code: "unsupported_capability", Message: fmt.Sprintf("%q is declared but has no MCP handler", cap.MCPName)})
		}
	}
}

func (s *Server) callFeedbackStatus(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	var input map[string]any
	if err := json.Unmarshal(args, &input); err != nil || len(input) != 0 {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "feedback_status arguments must be an empty object"})
		return
	}
	result, err := s.feedbackReadiness(ctx)
	if err != nil {
		s.writeDomainError(id, err)
		return
	}
	text := fmt.Sprintf("state=%s prepare_available=%t submit_available=%t", result.State, result.PrepareAvailable, result.SubmitAvailable)
	s.writeToolResult(id, toolCallResult{Content: []toolContentItem{{Type: "text", Text: text}}, StructuredContent: result})
}

func (s *Server) callPrepareFeedback(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	var a feedbackToolArgs
	if err := json.Unmarshal(args, &a); err != nil {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "arguments must be a valid feedback object"})
		return
	}
	result, err := s.svc.PrepareFeedback(ctx, a.Draft)
	if err != nil {
		s.writeDomainError(id, err)
		return
	}
	text := fmt.Sprintf("status=%s fingerprint=%s dedupe=%s", result.Status, result.Fingerprint, result.DedupeDecision)
	s.writeToolResult(id, toolCallResult{Content: []toolContentItem{{Type: "text", Text: text}}, StructuredContent: result})
}

func (s *Server) callSubmitFeedback(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	var a feedbackToolArgs
	if err := json.Unmarshal(args, &a); err != nil {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "arguments must be a valid feedback object"})
		return
	}
	if len(a.PreparedDraft) != 0 {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(args, &fields)
		for key := range fields {
			if key != "draft" && key != "write_mode" && key != "idempotency_key" {
				s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "draft cannot be mixed with flat feedback fields or other prepared-report output"})
				return
			}
		}
		draft, err := feedback.DecodeDraftJSON(a.PreparedDraft)
		if err != nil {
			s.writeDomainError(id, err)
			return
		}
		a.Draft = draft
	}
	if strings.TrimSpace(a.WriteMode) != string(service.WriteModeLive) {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "write_mode must be live"})
		return
	}
	if strings.TrimSpace(a.IdempotencyKey) == "" {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "idempotency_key is required"})
		return
	}
	result, err := s.svc.SubmitFeedback(ctx, service.SubmitFeedbackRequest{Draft: a.Draft, Mode: service.WriteModeLive, IdempotencyKey: strings.TrimSpace(a.IdempotencyKey)})
	if err != nil {
		s.writeDomainError(id, err)
		return
	}
	text := fmt.Sprintf("status=%s fingerprint=%s dedupe=%s", result.Status, result.Fingerprint, result.DedupeDecision)
	if result.TicketNumber > 0 {
		text += fmt.Sprintf(" ticket=%d", result.TicketNumber)
	}
	s.writeToolResult(id, toolCallResult{Content: []toolContentItem{{Type: "text", Text: text}}, StructuredContent: result})
}

func (s *Server) callCreateIssue(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.CreateIssue, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Title = a.Title
		req.Body = a.Body
		req.Labels = a.Labels
		req.Milestone = a.Milestone
		return req
	})
}

func commentWriteSchemaProps(fields map[string]schemaProp) map[string]schemaProp {
	props := writeSchemaProps(fields)
	props["write_mode"] = schemaProp{Type: "string", Enum: []string{"live", "recover_only"}, Description: "live submits; recover_only checks the original receipt and may perform GET-only readback. It never submits, even with no receipt."}
	props["idempotency_key"] = schemaProp{Type: "string", Description: "Use the original key, body, parent and cache for recover_only; never replace the key after an uncertain submission."}
	return props
}

func (s *Server) callAddIssueComment(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.AddComment, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Number = a.Number
		req.IssueID = a.IssueID
		req.Body = a.Body
		req.RecoverOnly = strings.TrimSpace(a.WriteMode) == "recover_only"
		return req
	}, true)
}

func (s *Server) callUpdateIssueComment(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.UpdateComment, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Number = a.Number
		req.IssueID = a.IssueID
		req.CommentID = a.CommentID
		req.Body = a.Body
		return req
	})
}

func (s *Server) callUpdateIssue(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.UpdateIssue, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Number = a.Number
		req.IssueID = a.IssueID
		req.Title = a.Title
		req.Body = a.Body
		req.State = a.State
		req.Labels = a.Labels
		req.Milestone = a.Milestone
		req.ClearMilestone = a.ClearMilestone
		return req
	})
}

func (s *Server) callCreatePR(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.CreatePR, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Title = a.Title
		req.Body = a.Body
		req.Head = a.Head
		req.Base = a.Base
		return req
	})
}

func (s *Server) callUpdatePR(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.UpdatePR, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Number = a.Number
		req.Title = a.Title
		req.Body = a.Body
		req.State = a.State
		return req
	})
}

func (s *Server) callMergePR(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	// No URL, force, skip-check or unrelated write fields belong to this contract.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(args, &fields); err != nil {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "arguments must be a valid object"})
		return
	}
	for field := range fields {
		switch field {
		case "repo_id", "write_mode", "number", "sha", "strategy", "idempotency_key":
		default:
			s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "merge_pr accepts only repo_id, write_mode, number, sha, strategy and idempotency_key"})
			return
		}
	}
	s.callValidatedWriteTool(ctx, id, args, s.svc.MergePR, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Number = a.Number
		req.Sha = strings.ToLower(strings.TrimSpace(a.Sha))
		req.Strategy = strings.TrimSpace(a.Strategy)
		return req
	}, func(a writeToolArgs) string {
		if a.Number < 1 {
			return "number must be a positive repository-local pull request number"
		}
		if strings.TrimSpace(a.IdempotencyKey) == "" {
			return "idempotency_key is required; reuse the same key after an ambiguous outcome"
		}
		sha := strings.TrimSpace(a.Sha)
		if len(sha) != 40 && len(sha) != 64 {
			return "sha must be the full expected source head SHA (40 or 64 hexadecimal characters)"
		}
		if _, err := hex.DecodeString(sha); err != nil {
			return "sha must be the full expected source head SHA (40 or 64 hexadecimal characters)"
		}
		switch strings.TrimSpace(a.Strategy) {
		case "", "merge", "squash", "rebase":
			return ""
		default:
			return "strategy must be merge, squash, or rebase"
		}
	})
}

func (s *Server) callListMilestones(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	var a writeToolArgs
	if err := json.Unmarshal(args, &a); err != nil {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "arguments must be a valid object"})
		return
	}
	if strings.TrimSpace(a.RepoID) == "" {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "repo_id is required"})
		return
	}
	result, err := s.svc.ListMilestones(ctx, service.MilestoneListRequest{RepoID: a.RepoID, Repo: a.RepoID, State: a.State, PerPage: a.PerPage})
	if err != nil {
		s.writeOperationalError(id, err, domainErrorContext{Operation: "list_milestones", RepoID: a.RepoID})
		return
	}
	s.writeToolResult(id, toolCallResult{Content: []toolContentItem{{Type: "text", Text: fmt.Sprintf("repo_id=%s milestones=%d", result.RepoID, result.Count)}}, StructuredContent: result})
}

func (s *Server) callListPushRemoteMirrors(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	var a writeToolArgs
	if err := json.Unmarshal(args, &a); err != nil {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "arguments must be a valid object"})
		return
	}
	if strings.TrimSpace(a.RepoID) == "" {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "repo_id is required"})
		return
	}
	result, err := s.svc.ListPushRemoteMirrors(ctx, service.PushMirrorListRequest{RepoID: a.RepoID, Repo: a.RepoID})
	if err != nil {
		s.writeOperationalError(id, err, domainErrorContext{Operation: "list_push_remote_mirrors", RepoID: a.RepoID})
		return
	}
	s.writeToolResult(id, toolCallResult{Content: []toolContentItem{{Type: "text", Text: fmt.Sprintf("repo_id=%s push_mirrors=%d", result.RepoID, result.Count)}}, StructuredContent: result})
}

func (s *Server) callTriggerPushRemoteMirror(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.TriggerPushRemoteMirror, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.ID = strings.TrimSpace(a.MirrorID)
		return req
	})
}

func (s *Server) callWaitPushRemoteMirror(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	var a writeToolArgs
	if err := json.Unmarshal(args, &a); err != nil {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "arguments must be a valid object"})
		return
	}
	if strings.TrimSpace(a.RepoID) == "" {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "repo_id is required"})
		return
	}
	var after time.Time
	if strings.TrimSpace(a.After) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(a.After))
		if err != nil {
			s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "after must be an RFC3339 timestamp"})
			return
		}
		after = parsed.UTC()
	}
	result, err := s.svc.WaitPushRemoteMirror(ctx, service.PushMirrorWaitRequest{RepoID: a.RepoID, Repo: a.RepoID, MirrorID: a.MirrorID, After: after, TimeoutSeconds: a.TimeoutSeconds})
	if err != nil {
		s.writeOperationalError(id, err, domainErrorContext{Operation: "wait_push_remote_mirror", RepoID: a.RepoID})
		return
	}
	s.writeToolResult(id, toolCallResult{Content: []toolContentItem{{Type: "text", Text: fmt.Sprintf("repo_id=%s mirror_id=%s status=%s", result.RepoID, result.MirrorID, result.Status)}}, StructuredContent: result})
}

func (s *Server) callCreateMilestone(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.CreateMilestone, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Title = a.Title
		req.Description = a.Description
		req.DueOn = a.DueOn
		req.State = a.State
		return req
	})
}

func (s *Server) callUpdateMilestone(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.UpdateMilestone, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Milestone = a.Milestone
		req.Title = a.Title
		req.Description = a.Description
		req.DueOn = a.DueOn
		req.State = a.State
		return req
	})
}

func (s *Server) callSetIssueMilestone(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.SetIssueMilestone, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Number = a.Number
		req.IssueID = a.IssueID
		req.Milestone = a.Milestone
		return req
	})
}

func (s *Server) callClearIssueMilestone(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.ClearIssueMilestone, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Number = a.Number
		req.IssueID = a.IssueID
		return req
	})
}

func (s *Server) callAddPRComment(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.AddPRComment, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Number = a.Number
		req.Body = a.Body
		req.RecoverOnly = strings.TrimSpace(a.WriteMode) == "recover_only"
		return req
	}, true)
}

func (s *Server) callAddPRReviewComment(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	handler := func(ctx context.Context, req service.WriteCommandRequest) (service.WriteCommandResult, error) {
		if req.Line <= 0 {
			return service.WriteCommandResult{}, service.ErrInvalidQuery{Field: "line", Message: "line is required; position is not a diff-hunk offset"}
		}
		return s.svc.AddPRReviewComment(ctx, req)
	}
	s.callWriteTool(ctx, id, args, handler, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Number = a.Number
		req.Body = a.Body
		req.Path = a.Path
		req.Line = a.Line
		req.StartLine = a.StartLine
		req.EndLine = a.EndLine
		req.Position = a.Position
		return req
	})
}

func (s *Server) callReplyPRReviewComment(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.ReplyPRReviewComment, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Number = a.Number
		req.DiscussionID = a.DiscussionID
		req.ParentID = a.ParentID
		req.Body = a.Body
		return req
	})
}

func (s *Server) callLinkPRIssue(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.LinkPRIssue, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Number = a.PRNumber
		req.IssueNumber = a.IssueNumber
		req.IssueID = a.IssueID
		req.Strategy = strings.TrimSpace(a.Strategy)
		return req
	})
}

func (s *Server) callCreatePage(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.CreatePage, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Slug = a.Slug
		req.Path = a.Path
		req.Title = a.Title
		req.Body = a.Body
		return req
	})
}

func (s *Server) callUpdatePage(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.UpdatePage, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Slug = a.Slug
		req.Path = a.Path
		req.Sha = a.Sha
		req.Title = a.Title
		req.Body = a.Body
		return req
	})
}

func (s *Server) callDeletePage(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.DeletePage, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Slug = a.Slug
		req.Path = a.Path
		req.Sha = a.Sha
		return req
	})
}

func (s *Server) callAddLabel(ctx context.Context, id *json.RawMessage, args json.RawMessage) {
	s.callWriteTool(ctx, id, args, s.svc.AddLabel, func(a writeToolArgs) service.WriteCommandRequest {
		req := writeRequestFromArgs(a)
		req.Number = a.Number
		req.IssueID = a.IssueID
		req.Label = a.Label
		return req
	})
}

func (s *Server) callWriteTool(ctx context.Context, id *json.RawMessage, args json.RawMessage, handler func(context.Context, service.WriteCommandRequest) (service.WriteCommandResult, error), build func(writeToolArgs) service.WriteCommandRequest, allowCommentRecovery ...bool) {
	s.callValidatedWriteTool(ctx, id, args, handler, build, func(a writeToolArgs) string {
		strategy := strings.TrimSpace(a.Strategy)
		if strategy != "" && strategy != "auto" && strategy != "description_fallback" {
			return "strategy must be auto or description_fallback"
		}
		return ""
	}, allowCommentRecovery...)
}

func (s *Server) callValidatedWriteTool(ctx context.Context, id *json.RawMessage, args json.RawMessage, handler func(context.Context, service.WriteCommandRequest) (service.WriteCommandResult, error), build func(writeToolArgs) service.WriteCommandRequest, validate func(writeToolArgs) string, allowCommentRecovery ...bool) {
	var a writeToolArgs
	if err := json.Unmarshal(args, &a); err != nil {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "arguments must be a valid object"})
		return
	}
	if strings.TrimSpace(a.RepoID) == "" {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "repo_id is required"})
		return
	}
	mode := strings.TrimSpace(a.WriteMode)
	recovery := len(allowCommentRecovery) != 0 && allowCommentRecovery[0] && mode == "recover_only"
	if mode != string(service.WriteModeLive) && !recovery {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "write_mode must be live"})
		return
	}
	if recovery && strings.TrimSpace(a.IdempotencyKey) == "" {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: "recover_only requires the original idempotency_key"})
		return
	}
	if message := validate(a); message != "" {
		s.writeError(id, -32602, "Invalid params", &errorData{Code: "invalid_arguments", Message: message})
		return
	}
	result, err := handler(ctx, build(a))
	if err != nil {
		s.writeOperationalError(id, err, domainErrorContext{Operation: "write", RepoID: a.RepoID})
		return
	}
	text := fmt.Sprintf("status=%s command=%s", result.Status, result.Command)
	if commentID := result.ConfirmedTopLevelCommentID(); commentID != "" {
		text += " comment_id=" + commentID
		if result.TargetKind == "pull_request" && result.RemoteNumber > 0 {
			text += fmt.Sprintf(" pr_number=%d", result.RemoteNumber)
		}
	}
	if result.StableSourceID != "" || result.IssueNumber > 0 {
		text += fmt.Sprintf(" stable_source_id=%s issue_number=%d", result.StableSourceID, result.IssueNumber)
	}
	if result.Milestone != nil {
		text += fmt.Sprintf(" milestone_id=%s milestone_remote_id=%s milestone_cleared=%t", result.Milestone.ID, result.Milestone.RemoteID, result.Milestone.Cleared)
	}
	s.writeToolResult(id, toolCallResult{Content: []toolContentItem{{Type: "text", Text: text}}, StructuredContent: result})
}

func writeRequestFromArgs(a writeToolArgs) service.WriteCommandRequest {
	return service.WriteCommandRequest{RepoID: a.RepoID, Repo: a.RepoID, Mode: service.WriteModeLive, ID: a.ID, IdempotencyKey: strings.TrimSpace(a.IdempotencyKey)}
}
