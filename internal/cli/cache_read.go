package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"gitcode-mcp/internal/service"
)

func writeCachedReadError(w io.Writer, opts options, plan startupPlan, err error) int {
	var miss service.CacheReadError
	if !errors.As(err, &miss) {
		return writeError(w, opts.format, err)
	}
	remediation := service.CacheReadOperatorHandoff
	// A cached CLI read never reads credentials to decide how to recover.
	if !opts.offline && !opts.fixture && plan.ServiceConfig.CapabilityPolicy.Require("cli", "sync") == nil {
		if command := miss.SyncCommand(); command != "" {
			retry := "then retry."
			if miss.Evidence.State == service.CacheReadRecordNotCached {
				command += " --format json"
				retry = "then retry with the returned record.stable_source_id."
			}
			remediation = "With authorized live credentials, run " + command + ", " + retry
			if opts.cachePath != "" {
				remediation = "With authorized live credentials, append the original --cache-path option to " + command + " before running it, " + retry
			}
		}
	}
	code, class := exitCode(err), failureClass(err)
	if opts.format == "json" {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": miss.Error(), "exit_code": code, "failure_class": class,
			"cache_read": miss.Evidence, "remediation": remediation,
		})
	} else {
		fmt.Fprintf(w, "%s\n%s%s\nfailure_class: %s\n", miss.Error(), miss.Evidence.Text(), remediation, class)
	}
	return code
}
