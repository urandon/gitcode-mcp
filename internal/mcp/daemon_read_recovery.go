package mcp

import (
	"encoding/json"

	"gitcode-mcp/internal/servicectl"
)

func (s *Server) writeDaemonReadError(id *json.RawMessage, method, repoID string, err error) bool {
	d, ok := servicectl.DescribeDaemonRead(method, err)
	if !ok {
		return false
	}
	code := -32000
	switch d.Code {
	case "repository_docs_source_selector_required", "local_git_invalid_argument", "invalid_query", "invalid_arguments":
		code = -32602
	}
	// Some clients present only error.message, not error.data.
	s.writeError(id, code, d.Text(), &errorData{
		Code: d.Code, FailureClass: d.Code, Operation: d.Operation,
		Message: d.Message, Remediation: d.Remediation, RepoID: repoID,
	})
	return true
}
