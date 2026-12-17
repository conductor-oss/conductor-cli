package foundry

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

func TestTruncatedResponseRetriesOnlyReads(t *testing.T) {
	for _, tc := range []struct {
		name, method string
		retry        int
		calls        int32
		wantError    bool
	}{
		{"read without retries", http.MethodGet, 0, 1, true},
		{"read retries", http.MethodGet, 1, 2, false},
		{"creation is not replayed", http.MethodPost, 2, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if calls.Add(1) == 1 {
					w.Header().Set("Content-Length", "100")
					_, _ = io.WriteString(w, `{"items":`)
					return
				}
				_, _ = io.WriteString(w, `{"items":[]}`)
			}))
			defer server.Close()
			client, err := NewWithRetry(server.URL, "", DefaultTimeouts(), tc.retry)
			if err != nil {
				t.Fatal(err)
			}
			defer client.CloseIdleConnections()
			var result Page[Workspace]
			err = client.do(context.Background(), tc.method, foundryurl.Paths().Workspaces(), nil, nil, &result)
			if calls.Load() != tc.calls || (err != nil) != tc.wantError {
				t.Fatalf("calls=%d error=%v; want calls=%d error=%t", calls.Load(), err, tc.calls, tc.wantError)
			}
			if err != nil {
				failure := fault.From(err)
				if failure.Exit != 1 || !failure.Retryable || failure.Message != "HTTP transport failed" {
					t.Fatalf("truncated response misclassified: %+v", failure)
				}
			}
		})
	}
}

func TestMalformedJSONIsNotRetried(t *testing.T) {
	for _, body := range []string{`{"items":`, `{invalid`, ""} {
		t.Run(body, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				_, _ = io.WriteString(w, body)
			}))
			defer server.Close()
			client, err := New(server.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			defer client.CloseIdleConnections()
			_, err = client.ListWorkspaces(context.Background())
			if err == nil || calls.Load() != 1 {
				t.Fatalf("calls=%d error=%v", calls.Load(), err)
			}
			failure := fault.From(err)
			if failure.Exit != 1 || failure.Retryable || !strings.Contains(failure.Message, "invalid Foundry response") {
				t.Fatalf("malformed JSON misclassified: %+v", failure)
			}
		})
	}
}
