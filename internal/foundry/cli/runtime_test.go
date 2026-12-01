package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

const runtimeTestID = "0199a013-0001-7000-8000-000000000001"

func TestRuntimeApplyWire(t *testing.T) {
	for _, tc := range []struct {
		name        string
		flags       []string
		input, want string
		wait        bool
	}{
		{"env replaces", []string{"--env", "A=x,y=z", "--env", "EMPTY="}, "", `{"env":{"A":"x,y=z","EMPTY":""}}`, false},
		{"args preserve env", []string{"--args-json", `["--queue","orders"]`}, "", `{"args":["--queue","orders"]}`, false},
		{"clear both", []string{"--clear-env", "--clear-args"}, "", `{"args":[],"env":{}}`, false},
		{"file preserves args", []string{"--file", "-"}, `{"env":{}}`, `{"env":{}}`, false},
		{"wait", []string{"--clear-env", "--wait"}, "", `{"env":{}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posts, polls atomic.Int32
			server := runtimeTestServer(t, tc.want, &posts, &polls)
			defer server.Close()
			flags := append([]string{"--json", "runtime", "apply", "--identifier", runtimeTestID}, tc.flags...)
			code, out, stderr := invoke(t, testurl.New(*testutil.URL(t, server.URL)).Proxy().String(), flags, tc.input)
			if code != 0 || posts.Load() != 1 {
				t.Fatalf("code=%d posts=%d out=%s stderr=%s", code, posts.Load(), out, stderr)
			}
			var receipt core.Accepted
			if err := json.Unmarshal([]byte(out), &receipt); err != nil {
				t.Fatal(err)
			}
			if !tc.wait {
				if polls.Load() != 0 || receipt.Run != nil {
					t.Fatalf("unexpected polling: %s", out)
				}
				return
			}
			if polls.Load() != 1 || receipt.Run == nil || receipt.Run.RuntimeConfiguration == nil {
				t.Fatalf("missing run: %s", out)
			}
			if !strings.Contains(out, `"args": []`) || !strings.Contains(out, `"env": {}`) {
				t.Fatalf("lost clear fields: %s", out)
			}
		})
	}
}

func TestRuntimeInvalidBeforeNetwork(t *testing.T) {
	for _, tc := range []struct {
		flags []string
		input string
	}{
		{nil, ""},
		{[]string{"--env", "A"}, ""},
		{[]string{"--env", "A=x", "--env", "A=y"}, ""},
		{[]string{"--env", "1BAD=x"}, ""},
		{[]string{"--env", "CONDUCTOR_AUTH_KEY=x"}, ""},
		{[]string{"--env", "A=x", "--clear-env"}, ""},
		{[]string{"--args-json", "null"}, ""},
		{[]string{"--args-json", "[null]"}, ""},
		{[]string{"--args-json", `["a\u0000"]`}, ""},
		{[]string{"--file", "-"}, `{"env":null}`},
		{[]string{"--file", "-"}, `{"env":{"A":null}}`},
		{[]string{"--file", "-"}, `{"unknown":[]}`},
		{[]string{"--file", "-"}, `{} {}`},
		{[]string{"--file", "-", "--env", "A=x"}, `{"env":{}}`},
		{[]string{"--env", "A=" + strings.Repeat("x", 65536)}, ""},
	} {
		flags := append([]string{"runtime", "apply", "--identifier", runtimeTestID}, tc.flags...)
		code, _, stderr := invoke(t, urlutil.Origin(urlutil.HTTP, testurl.UnreachableHost).String(), flags, tc.input)
		if code != 2 {
			t.Errorf("flags=%v: code=%d stderr=%s", tc.flags, code, stderr)
		}
	}
}

func TestRuntimeFailureRetainsAppliedStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			_, _ = fmt.Fprintf(w, `{"runId":"run-configure","state":"ACCEPTED","subject":{"kind":"DEPLOYMENT","id":%q}}`, runtimeTestID)
			return
		}
		_, _ = io.WriteString(w, `{"runId":"run-configure","state":"FAILED","action":"CONFIGURE_DEPLOYMENT","runtimeConfiguration":{"applicationState":"APPLIED","rolloutState":"FAILED"}}`)
	}))
	defer server.Close()
	code, _, stderr := invoke(t, server.URL, []string{"runtime", "apply", "--identifier", runtimeTestID, "--clear-env", "--wait"}, "")
	if code == 0 || !strings.Contains(stderr, "APPLIED") || !strings.Contains(stderr, "may remain applied") || !strings.Contains(stderr, "run-configure") {
		t.Fatalf("code=%d stderr=%s", code, stderr)
	}
}

func TestRuntimeSubmissionNotRetried(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	code, _, stderr := invoke(t, server.URL, []string{"runtime", "apply", "--identifier", runtimeTestID, "--clear-env", "--retry", "3"}, "")
	if code == 0 || calls.Load() != 1 {
		t.Fatalf("code=%d requests=%d stderr=%s", code, calls.Load(), stderr)
	}
}

func runtimeTestServer(t *testing.T, expected string, posts, polls *atomic.Int32) *httptest.Server {
	t.Helper()
	proxy := testurl.Paths().Proxy().String()
	configurePath := testutil.AppendPath(t, proxy, foundryurl.Paths().ConfigureDeployment(runtimeTestID).EscapedPath())
	runPath := testutil.AppendPath(t, proxy, foundryurl.Paths().Run("run-configure").EscapedPath())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.EscapedPath() == configurePath:
			posts.Add(1)
			data, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			var got, want any
			if err = json.Unmarshal(data, &got); err != nil {
				t.Error(err)
			}
			if err = json.Unmarshal([]byte(expected), &want); err != nil {
				t.Error(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("body %s; want %s", data, expected)
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = fmt.Fprintf(w, `{"runId":"run-configure","state":"ACCEPTED","subject":{"kind":"DEPLOYMENT","id":%q}}`, runtimeTestID)
		case r.Method == http.MethodGet && r.URL.EscapedPath() == runPath:
			polls.Add(1)
			_, _ = io.WriteString(w, `{"runId":"run-configure","state":"SUCCEEDED","action":"CONFIGURE_DEPLOYMENT","runtimeConfiguration":{"requested":{"env":{}},"applied":{"args":[],"env":{}},"applicationState":"APPLIED","rolloutState":"SUCCEEDED"}}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	return server
}
