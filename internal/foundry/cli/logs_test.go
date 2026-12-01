package cli

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

const cliLogLine = `{"type":"log","timestamp":"2026-10-28T20:00:00.123Z","message":"ready","source":{"id":"opaque"}}` + "\n"

func TestLogsInvocations(t *testing.T) {
	for _, tc := range []struct {
		args        []string
		tail, since string
		follow      bool
	}{
		{nil, "all", "", false}, {[]string{"-f"}, "all", "", true},
		{[]string{"--tail", "0", "-f"}, "0", "", true}, {[]string{"--tail", "100", "-f"}, "100", "", true},
		{[]string{"--tail", "100"}, "100", "", false}, {[]string{"--tail", "all", "-f"}, "all", "", true},
		{[]string{"--tail", "0"}, "0", "", false}, {[]string{"--since", "1h"}, "all", "1h", false},
		{[]string{"--since", "1h", "-f"}, "all", "1h", true},
		{[]string{"--since", "2026-10-28T13:00:00.123456789-07:00", "--tail", "100"}, "100", "2026-10-28T13:00:00.123456789-07:00", false},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != foundryurl.Paths().DeploymentLogs(testutil.DeploymentID).Path {
					t.Errorf("path %s", r.URL.Path)
				}
				q := r.URL.Query()
				if q.Get(foundryurl.QueryTail) != tc.tail || q.Get(foundryurl.QuerySince) != tc.since || q.Get(foundryurl.QueryFollow) != strconv.FormatBool(tc.follow) {
					t.Errorf("query %v", q)
				}
				w.Header().Set("Content-Type", "application/x-ndjson")
				if tc.tail != "0" {
					_, _ = io.WriteString(w, cliLogLine)
				}
				if tc.follow {
					_, _ = io.WriteString(w, cliLogLine+`{"type":"error","code":"LOG_CREDENTIALS_EXPIRED"}`)
				} else {
					_, _ = io.WriteString(w, `{"type":"end"}`)
				}
			}))
			defer server.Close()
			args := append([]string{"logs", "--identifier", testutil.DeploymentID}, tc.args...)
			code, out, stderr := invoke(t, server.URL, args, "")
			want, lines := 0, 1
			if tc.tail == "0" {
				lines = 0
			}
			if tc.follow {
				want = 5
				lines++
			}
			if code != want || strings.Count(testutil.TableText(t, out), "ready\n") != lines {
				t.Fatalf("code %d output %q stderr %s", code, out, stderr)
			}
			assertLogExpiryHint(t, tc.follow, stderr)
		})
	}
}

func TestLogsInTerminalPrintsNoProgress(t *testing.T) {
	fixtures := testutil.NewServer(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != foundryurl.Paths().DeploymentLogs(testutil.DeploymentID).Path {
			fixtures.Config.Handler.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = io.WriteString(w, cliLogLine+`{"type":"end"}`)
	}))
	defer server.Close()
	var out, stderr bytes.Buffer
	streams := Streams{In: strings.NewReader(""), Out: &out, Err: &stderr, InTTY: true, OutTTY: true, ErrTTY: true}
	env := map[string]string{"FOUNDRY_CONFIG": testutil.Config(t, ""), "FOUNDRY_URL": server.URL}
	if code := Run(context.Background(), []string{"logs", "--name", "demo"}, streams, env); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if testutil.TableText(t, out.String()) != "MESSAGE\nready\n" || strings.Contains(stderr.String(), "Resolve:") || strings.Contains(stderr.String(), "Total:") {
		t.Fatalf("stdout %q stderr %q", out.String(), stderr.String())
	}
}

func TestLogsInvalidBeforeConnection(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	cases := [][]string{
		{"--tail", "-1"}, {"--tail", "no"}, {"--tail", "18446744073709551616"}, {"--tail", ""}, {"--tail", "+1"}, {"--tail"},
		{"--since", ""}, {"--since", "-1h"}, {"--since", "1d"}, {"--since", "bad"},
		{"--format", "table {{.message}}"}, {"--format", "{{"}, {"--json", "--csv"}, {"--json", "--format", "{{.message}}"}, {"--csv", "--format", "{{.message}}"},
		{"--follow=perhaps"},
	}
	for _, extra := range cases {
		args := append([]string{"logs", "--identifier", testutil.DeploymentID}, extra...)
		code, out, stderr := invoke(t, server.URL, args, "")
		if code != 2 || out != "" {
			t.Errorf("%v: %d %q %s", extra, code, out, stderr)
		}
	}
	for _, extra := range [][]string{{}, {"--name", "-"}, {"--identifier", "-"}, {"--name", "demo", "--identifier", testutil.DeploymentID}} {
		code, _, stderr := invoke(t, server.URL, append([]string{"logs"}, extra...), "demo\n")
		if code != 2 {
			t.Errorf("selector %v: %d %s", extra, code, stderr)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("invalid invocations made %d requests", calls.Load())
	}
}

func TestLogsDiscoveryAndShorthand(t *testing.T) {
	code, out, stderr := invoke(t, "", []string{"--help"}, "")
	if code != 0 || !strings.Contains(out, "logs") {
		t.Fatalf("root help %d %s %s", code, out, stderr)
	}
	for _, args := range [][]string{{"logs", "--help"}, {"log", "--help"}} {
		code, out, stderr = invoke(t, "", args, "")
		if code != 0 || !strings.Contains(out, "-f, --follow") || strings.Contains(out, "-f, --format") || !strings.Contains(out, "JSONL") {
			t.Fatalf("help %d %s %s", code, out, stderr)
		}
	}
	server := testutil.NewServer(t)
	code, out, stderr = invoke(t, server.URL, []string{"get", "--name", "demo", "-f", "{{.sandbox.identifier}}"}, "")
	if code != 0 || out != "demo\n" {
		t.Fatalf("existing -f: %d %s %s", code, out, stderr)
	}
	for _, format := range []string{"--json", "--csv", "--format"} {
		for _, before := range []bool{false, true} {
			checkLogFlagPosition(t, format, before)
		}
	}
}

func checkLogFlagPosition(t *testing.T, format string, before bool) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get(foundryurl.QueryFollow) != "true" {
			t.Error("-f did not follow")
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = io.WriteString(w, cliLogLine+`{"type":"error","code":"LOG_RESOURCE_NOT_FOUND"}`)
	}))
	defer server.Close()
	flags := []string{"-f", format}
	if format == "--format" {
		flags = append(flags, "{{.message}} {{.source.id}}")
	}
	args := []string{"logs", "--identifier", testutil.DeploymentID}
	if before {
		args = append(flags, args...)
	} else {
		args = append(args, flags...)
	}
	code, out, stderr := invoke(t, server.URL, args, "")
	if code != 3 {
		t.Fatalf("%v: %d %s", args, code, stderr)
	}
	switch format {
	case "--json":
		var item foundry.LogRecord
		if json.Unmarshal([]byte(out), &item) != nil || item.Source.ID != "opaque" {
			t.Fatal(out)
		}
	case "--csv":
		rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
		if err != nil || len(rows) != 2 {
			t.Fatalf("%s %v", out, err)
		}
	case "--format":
		if out != "ready opaque\n" {
			t.Fatal(out)
		}
	}
}

func TestLogCompletion(t *testing.T) {
	code, out, stderr := invoke(t, "", []string{"__complete", "lo"}, "")
	if code != 0 || !strings.Contains(out, "logs\t") {
		t.Fatalf("completion %d %s %s", code, out, stderr)
	}
}

type logPipeWriter struct{}

func (logPipeWriter) Write([]byte) (int, error) { return 0, syscall.EPIPE }

func TestLogsBrokenPipeAndCancellation(t *testing.T) {
	for _, broken := range []bool{false, true} {
		t.Run(strconv.FormatBool(broken), func(t *testing.T) {
			closed := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(closed)
				w.Header().Set("Content-Type", "application/x-ndjson")
				_, _ = io.WriteString(w, cliLogLine)
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}))
			defer server.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var stderr bytes.Buffer
			writer := io.Writer(logPipeWriter{})
			want := 0
			if !broken {
				writer = cancelLogWriter{cancel}
				want = 130
			}
			code := Run(ctx, []string{"logs", "--identifier", testutil.DeploymentID, "-f"}, Streams{Out: writer, Err: &stderr}, map[string]string{"FOUNDRY_CONFIG": testutil.Config(t, ""), "FOUNDRY_URL": server.URL})
			if code != want {
				t.Fatalf("code %d: %s", code, stderr.String())
			}
			select {
			case <-closed:
			case <-time.After(time.Second):
				t.Fatal("connection left open")
			}
		})
	}
}

type cancelLogWriter struct{ cancel context.CancelFunc }

func (w cancelLogWriter) Write(p []byte) (int, error) { w.cancel(); return len(p), nil }

func assertLogExpiryHint(t *testing.T, follow bool, stderr string) {
	t.Helper()
	if follow && !strings.Contains(stderr, "Run the command again") {
		t.Fatal(stderr)
	}
}
