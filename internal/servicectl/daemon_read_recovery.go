package servicectl

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"

	"gitcode-mcp/internal/cache"
)

// DaemonReadDiagnostic is a path-free public projection. The error belongs to
// one daemon-backed read, never to an implicit start, write, or remote probe.
type DaemonReadDiagnostic struct {
	Operation   string
	Code        string
	Message     string
	Remediation string
}

func (d DaemonReadDiagnostic) Text() string { return d.Message + " " + d.Remediation }

func daemonReadOperation(method string) (string, bool) {
	switch method {
	case "RepositoryDocs.Sources", "RepositoryDocs.Policy", "RepositoryDocs.Plan", "RepositoryDocs.Status", "RepositoryDocs.Search":
		return "repository_docs_" + strings.ToLower(strings.TrimPrefix(method, "RepositoryDocs.")), false
	case "RepositoryDocs.BoundPolicy", "RepositoryDocs.BoundStatus", "RepositoryDocs.BoundSearch":
		return "repository_docs_" + strings.ToLower(strings.TrimPrefix(method, "RepositoryDocs.Bound")), false
	case "LocalProjects.Status", "LocalProjects.List", "LocalProjects.Get", "LocalProjects.History", "LocalProjects.Search":
		return "local_project_" + strings.ToLower(strings.TrimPrefix(method, "LocalProjects.")), true
	default:
		return "", false
	}
}

type daemonReadEndpointError struct{}

func (daemonReadEndpointError) Error() string {
	return "the configured local daemon did not answer the read"
}
func (daemonReadEndpointError) DiagnosticCode() string { return "service_unavailable" }

func daemonReadTransportError(ctx context.Context, method string, err error) error {
	if operation, _ := daemonReadOperation(method); operation == "" || err == nil {
		return err
	}
	err = rpcCallerError(ctx, err)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return daemonReadEndpointError{}
}

func daemonReadPolicyError(code string) bool {
	switch code {
	case "capability_policy_denied", "capability_policy_mismatch", "capability_policy_unavailable", "capability_policy_unmapped", "capability_policy_invalid":
		return true
	default:
		return false
	}
}

func repositoryDocsDaemonReplyError(method string, response *RPCError) error {
	if strings.HasPrefix(method, "RepositoryDocs.Bound") &&
		(response.DiagnosticCode == "capability_policy_unmapped" ||
			response.DiagnosticCode == "" && response.Message == "unknown method: "+method) {
		return RPCDomainError{Code: "repository_docs_protocol_upgrade_required", Message: "daemon does not support this bound documentation read"}
	}
	return RPCDomainError{Code: response.DiagnosticCode, Message: "daemon read rejected"}
}

func daemonReadRPCCancelled(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "operation_cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "operation_timeout"
	default:
		return ""
	}
}

// Older daemons omit the ID on pre-dispatch policy denials. That exception
// cannot be used to claim success or make any statement about local authority.
func validDaemonReadResponse(data json.RawMessage, id int64, resp *observationRPCResponse) bool {
	if strictObservationResponse(data, resp) != nil || resp.JSONRPC != jsonrpcVersion {
		return false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return false
	}
	if resp.Error != nil {
		return len(resp.Result) == 0 && (string(resp.ID) == string(mustLocalID(id)) ||
			len(resp.ID) == 0 && daemonReadPolicyError(resp.Error.DiagnosticCode))
	}
	return len(fields["error"]) == 0 && string(resp.ID) == string(mustLocalID(id)) && len(resp.Result) > 0 && string(resp.Result) != "null"
}

func repositoryDocsReadResourceError(ctx context.Context, err error, code string) error {
	if cause := ctx.Err(); cause != nil {
		return cause
	}
	if daemonReadRPCCancelled(err) != "" {
		return err
	}
	return RepositoryDocsSourceUnavailableError{code: code}
}

func readEndpointUnreachable(err error) bool {
	var netOp *net.OpError
	return errors.As(err, &netOp) || errors.Is(err, io.EOF)
}

// DescribeDaemonRead keeps read recovery independent of transport, and only
// trusts known diagnostic codes, never a peer's message or a socket/path error.
func DescribeDaemonRead(method string, err error) (DaemonReadDiagnostic, bool) {
	op, local := daemonReadOperation(method)
	if op == "" || err == nil {
		return DaemonReadDiagnostic{}, false
	}
	d := DaemonReadDiagnostic{Operation: op, Code: "service_read_failed", Message: "The local daemon read could not be completed.", Remediation: "Ask the operator to check the selected local daemon and its configuration before retrying this read."}
	var coded interface{ DiagnosticCode() string }
	code := ""
	if errors.As(err, &coded) {
		code = coded.DiagnosticCode()
	}
	switch {
	case code == "operation_cancelled" || errors.Is(err, context.Canceled):
		d.Code, d.Message, d.Remediation = "operation_cancelled", "The local read was cancelled.", "Repeat this read only if the result is still needed."
	case code == "operation_timeout" || errors.Is(err, context.DeadlineExceeded):
		d.Code, d.Message, d.Remediation = "operation_timeout", "The local read did not finish before its deadline.", "Check the selected daemon with gitcode-mcp service status, then retry the read if needed."
	case code == "service_unavailable" || readEndpointUnreachable(err):
		d.Code, d.Message = "service_unavailable", "This read requires the configured local daemon; its endpoint did not answer."
		start := "gitcode-mcp service start"
		if local {
			start = "gitcode-mcp service run with the trusted strict-local configuration"
		}
		d.Remediation = "Check gitcode-mcp service status. If it is stopped, ask the operator to explicitly start it with " + start + ", then retry this read."
	case daemonReadPolicyError(code):
		d.Code, d.Message, d.Remediation = code, "The trusted service policy could not authorize this read.", "Ask the operator to check the configured daemon and matching capability policy. Do not bypass the policy."
	case code == "service_stopping":
		d.Code, d.Message, d.Remediation = code, "The selected daemon is stopping.", "Wait for the operator-managed service to become ready before retrying this read."
	case code == "service_invalid_response":
		d.Code, d.Message, d.Remediation = code, "The local daemon did not return a valid response to this read.", "Ask the operator to verify the configured endpoint and daemon version before retrying."
	case code == "repository_docs_protocol_upgrade_required":
		d.Code, d.Message, d.Remediation = code, "The running daemon does not support this selected-cache documentation read.", "Check gitcode-mcp service status. Ask the operator to update or restart the configured daemon with a compatible binary and policy, then retry the read."
	case local:
		describeLocalProjectRead(&d, code)
	default:
		if errors.Is(err, cache.ErrNotFound) {
			code = "repository_docs_binding_unavailable"
		}
		describeRepositoryDocsRead(&d, code)
	}
	return d, true
}

func describeLocalProjectRead(d *DaemonReadDiagnostic, code string) {
	switch code {
	case "local_git_invalid_argument":
		d.Code, d.Message, d.Remediation = code, "The local project read arguments are invalid.", "Check the required typed selector and read arguments."
	case "local_git_unknown_project":
		d.Code, d.Message, d.Remediation = code, "The daemon does not know this project selector.", "Choose a registered selector from gitcode-mcp project status, or ask the operator to verify the strict-local configuration."
	case "local_git_not_found":
		d.Code, d.Message, d.Remediation = code, "The selected entity was not found in the local Git authority.", "Check the kind and stable ID against that project's local records."
	case "local_git_unavailable", "local_git_invalid_configuration", "local_git_invalid_schema", "local_git_unsupported_schema", "local_git_unsupported_store", "local_git_history_unavailable", "local_git_invalid_response", "local_git_unsupported_capability", "local_git_private_ipc_required", "local_git_service_busy":
		d.Code, d.Message, d.Remediation = code, "The local Git read is not available in the selected runtime.", "Ask the operator to verify the configured private local host and its Git authority. Retry only the read after it is ready."
	case "local_git_limit_exceeded":
		d.Code, d.Message, d.Remediation = code, "The local read exceeded its request or result bound.", "Use a narrower query or a smaller result limit."
	}
}

func describeRepositoryDocsRead(d *DaemonReadDiagnostic, code string) {
	switch code {
	case "repository_docs_source_selector_required":
		d.Code, d.Message, d.Remediation = code, "The documentation authority selector is incomplete.", "Use a matching registration ID, source registration ID, and positive source generation together. Discover them with repository_docs_sources if granted, or ask the operator. MCP may omit all three for sole-authority resolution."
	case "repository_docs_registration_not_found", "repository_docs_source_not_registered", "repository_docs_maintenance_registration_required":
		d.Code, d.Message, d.Remediation = code, "The daemon did not find a registered documentation authority for this selection.", "Ask the operator to verify the selected cache, enrollment, and local Git authority before retrying the read."
	case "repository_docs_source_ambiguous", "repository_docs_source_generation_conflict", "repository_docs_source_repo_conflict":
		d.Code, d.Message, d.Remediation = code, "The selected documentation authority could not be resolved uniquely or is no longer current.", "Refresh registered authorities with repository_docs_sources if granted, or ask the operator for the current matching selector."
	case "repository_docs_registration_unavailable", "repository_docs_registration_disabled", "repository_docs_source_unavailable", "repository_docs_source_invalid", "repository_docs_binding_unavailable", "repository_docs_cache_unavailable", "repository_docs_configuration_unavailable":
		d.Code, d.Message, d.Remediation = code, "The local documentation authority or its cache is unavailable for this read.", "Ask the operator to inspect the selected cache, repository binding, and enabled local Git authority."
	case "git_object_unavailable", "git_object_shallow", "git_object_partial_clone", "git_object_promisor_unavailable", "worktree_overlay_unavailable", "worktree_overlay_stale", "repository_docs_snapshot_stale":
		d.Code, d.Message, d.Remediation = code, "The selected Git revision or worktree content could not be read locally.", "Verify the requested revision and local Git objects; no fetch was performed by this read."
	case "repository_document_too_large", "repository_docs_policy_invalid", "semantic_provider_contract_invalid", "embedding_dimension_mismatch":
		d.Code, d.Message, d.Remediation = code, "The selected documentation request could not be evaluated.", "Check the committed policy, result bounds, or configured local search mode before retrying."
	case "invalid_query", "invalid_arguments":
		d.Code, d.Message, d.Remediation = code, "The documentation read arguments are invalid.", "Check the repository ID, query, and requested read limits."
	}
}
