package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"gitcode-mcp/internal/servicectl"
)

func writeDaemonReadError(w io.Writer, format, method string, err error) (int, bool) {
	d, ok := servicectl.DescribeDaemonRead(method, err)
	if !ok {
		return 0, false
	}
	code := 1
	if strings.HasPrefix(method, "RepositoryDocs.") && (d.Code == "repository_docs_source_selector_required" || d.Code == "invalid_query") {
		code = 4 // Existing CLI argument-error exit code.
	}
	if format == "json" {
		payload := map[string]any{"operation": d.Operation, "remediation": d.Remediation}
		if strings.HasPrefix(method, "LocalProjects.") {
			payload["code"], payload["message"] = d.Code, d.Message
		} else {
			payload["failure_class"], payload["error"], payload["exit_code"] = d.Code, d.Message, code
		}
		_ = json.NewEncoder(w).Encode(payload)
	} else {
		fmt.Fprintln(w, d.Code+": "+d.Text())
	}
	return code, true
}
