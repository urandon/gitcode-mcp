package servicectl

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

type expiredReadDeadline struct{ context.Context }

func (expiredReadDeadline) Deadline() (time.Time, bool) { return time.Unix(1, 0), true }

func TestDaemonReadSocketDeadlineBeforeContextTimer(t *testing.T) {
	ctx := expiredReadDeadline{context.Background()}
	for _, method := range []string{"LocalProjects.Get", "RepositoryDocs.Search"} {
		err := daemonReadTransportError(ctx, method, os.ErrDeadlineExceeded)
		d, ok := DescribeDaemonRead(method, err)
		if !ok || d.Code != "operation_timeout" || strings.Contains(d.Text(), "service start") || strings.Contains(d.Text(), "service run") {
			t.Fatal("socket deadline was misclassified as a missing daemon")
		}
	}
	if err := daemonReadTransportError(ctx, "LocalProjects.Mutate", os.ErrDeadlineExceeded); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("read recovery changed mutation transport handling")
	}
}

func TestDaemonReadWireRejectsUncorrelatedAuthority(t *testing.T) {
	for _, tc := range []struct{ name, response, want string }{
		{"empty-object", `{}`, "service_invalid_response"},
		{"null", `null`, "service_invalid_response"},
		{"null-result", `{"jsonrpc":"2.0","id":1,"result":null}`, "service_invalid_response"},
		{"wrong-version", `{"jsonrpc":"1.0","id":1,"result":{}}`, "service_invalid_response"},
		{"wrong-id", `{"jsonrpc":"2.0","id":2,"error":{"code":-32000,"diagnostic_code":"repository_docs_registration_not_found"}}`, "service_invalid_response"},
		{"missing-id", `{"jsonrpc":"2.0","error":{"code":-32000,"diagnostic_code":"repository_docs_registration_not_found"}}`, "service_invalid_response"},
		{"both", `{"jsonrpc":"2.0","id":1,"result":{},"error":{"code":-32000,"diagnostic_code":"repository_docs_registration_not_found"}}`, "service_invalid_response"},
		{"explicit-null-error", `{"jsonrpc":"2.0","id":1,"result":{},"error":null}`, "service_invalid_response"},
		{"authority", `{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"synthetic-private","diagnostic_code":"repository_docs_registration_not_found"}}`, "repository_docs_registration_not_found"},
		{"legacy-policy", `{"jsonrpc":"2.0","error":{"code":-32000,"message":"synthetic-private","diagnostic_code":"capability_policy_denied"}}`, "capability_policy_denied"},
		{"bound-legacy-unmapped", `{"jsonrpc":"2.0","error":{"code":-32000,"diagnostic_code":"capability_policy_unmapped"}}`, "repository_docs_protocol_upgrade_required"},
		{"bound-current-policy-denial", `{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"diagnostic_code":"capability_policy_denied"}}`, "capability_policy_denied"},
		{"correlated-success", `{"jsonrpc":"2.0","id":1,"result":{"repo_id":"example/repo"}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			methods := []string{"RepositoryDocs.Sources"}
			if tc.name == "legacy-policy" {
				methods = append(methods, "LocalProjects.Status")
			}
			if strings.HasPrefix(tc.name, "bound-") {
				methods = []string{"RepositoryDocs.BoundSearch"}
			}
			for _, method := range methods {
				f, err := os.CreateTemp(".", "read-peer-")
				if err != nil {
					t.Fatal("cannot allocate listener name")
				}
				f.Close()
				listener := startTestUnixListener(t, f.Name())
				done := make(chan struct{})
				go func() {
					defer close(done)
					conn, err := listener.Accept()
					if err != nil {
						return
					}
					defer conn.Close()
					_ = conn.SetDeadline(time.Now().Add(time.Second))
					var request RPCRequest
					if json.NewDecoder(conn).Decode(&request) == nil {
						_, _ = io.WriteString(conn, tc.response+"\n")
					}
				}()
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				client := &RPCClient{Address: f.Name()}
				var result RepositoryDocsSourceListResult
				err = client.Call(ctx, method, nil, &result)
				cancel()
				_ = listener.Close()
				<-done
				if tc.want == "" {
					if err != nil || result.RepoID != "example/repo" {
						t.Fatal("valid correlated success was not decoded")
					}
					continue
				}
				d, ok := DescribeDaemonRead(method, err)
				if !ok || d.Code != tc.want || strings.Contains(d.Text(), "synthetic-private") || strings.Contains(d.Text(), "service start") {
					t.Fatalf("wanted %s, got %s", tc.want, d.Code)
				}
			}
		})
	}
}
