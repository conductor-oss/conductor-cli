package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestRunsMonitoringAndCancellation(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"SUCCEEDED", "FAILED", "CANCELLED", "OUTCOME_UNKNOWN"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			var polls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				current := state
				if polls.Add(1) == 1 {
					current = "RUNNING"
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"runId": testutil.RunID, "state": current, "stages": []any{}})
			}))
			defer server.Close()
			code, out, err := invoke(t, server.URL, []string{"runs", "get", "-i", testutil.RunID, "-m", "--run-timeout", "1s", "--json"}, "")
			want := 8
			if state == "SUCCEEDED" {
				want = 0
			}
			if state == "OUTCOME_UNKNOWN" {
				want = 7
			}
			if code != want || polls.Load() < 2 {
				t.Fatalf("exit=%d polls=%d out=%s error=%s", code, polls.Load(), out, err)
			}
		})
	}

}

func TestRunFiltersAndValidation(t *testing.T) {
	var pages atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != foundryurl.Paths().Runs().EscapedPath() || r.URL.Query().Get(foundryurl.QueryState) != "RUNNING" || r.URL.Query().Get(foundryurl.QueryResourceID) != testutil.DeploymentID {
			t.Errorf("filters lost: %s", r.URL)
		}
		next := ""
		if pages.Add(1) == 1 {
			next = "page2"
		} else if r.URL.Query().Get(foundryurl.QueryAfter) != "page2" {
			t.Error("missing cursor")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{map[string]string{"runId": testutil.RunID, "state": "RUNNING"}}, "nextCursor": next})
	}))
	defer server.Close()
	code, out, err := invoke(t, server.URL, []string{"runs", "list", "--resource-id", testutil.DeploymentID, "--state", "RUNNING"}, "")
	if code != 0 || strings.Count(out, testutil.RunID) != 2 || pages.Load() != 2 {
		t.Fatalf("%d %s %s", code, out, err)
	}
	for _, args := range [][]string{{"runs", "get", "-i", "bad"}, {"runs", "list", "--state", "READY"}, {"runs", "get", "-i", testutil.RunID, "--run-timeout", "0s"}} {
		code, _, _ = invoke(t, server.URL, args, "")
		if code != 2 {
			t.Fatalf("%v exit=%d", args, code)
		}
	}
	if pages.Load() != 2 {
		t.Fatal("invalid input reached server")
	}
}

func TestTUIUnavailable(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"list", "--help"}} {
		code, out, err := invoke(t, "", args, "")
		if code != 0 || strings.Contains(out, "tui") {
			t.Fatalf("%d %s %s", code, out, err)
		}
	}
	code, _, err := invoke(t, "", []string{"--tui"}, "")
	if code != 2 || !strings.Contains(err, "unknown flag: --tui") {
		t.Fatal(err)
	}
}

func TestRunCancellation(t *testing.T) {
	t.Run("cancel waits for cancellation", func(t *testing.T) {
		var cancels, reads atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method + " " + r.URL.Path {
			case "POST " + foundryurl.Paths().CancelRun(testutil.RunID).EscapedPath():
				cancels.Add(1)
				_, _ = w.Write([]byte(`{"runId":"` + testutil.RunID + `","state":"CANCELLING"}`))
			case "GET " + foundryurl.Paths().Run(testutil.RunID).EscapedPath():
				reads.Add(1)
				_, _ = w.Write([]byte(`{"runId":"` + testutil.RunID + `","state":"CANCELLED"}`))
			default:
				t.Errorf("unexpected %s %s", r.Method, r.URL)
			}
		}))
		defer server.Close()
		for _, wait := range []bool{false, true} {
			args := []string{"runs", "cancel", "-i", testutil.RunID}
			wantReads, wantState := int32(0), "CANCELLING"
			if wait {
				args = append(args, "--wait")
				wantReads, wantState = 1, "CANCELLED"
			}
			code, out, err := invoke(t, server.URL, args, "")
			if code != 0 || reads.Load() != wantReads || !strings.Contains(out, wantState) {
				t.Fatalf("wait=%t reads=%d exit=%d %s %s", wait, reads.Load(), code, out, err)
			}
		}
		if cancels.Load() != 2 || reads.Load() != 1 {
			t.Fatalf("cancel=%d get=%d", cancels.Load(), reads.Load())
		}
	})
}

func TestFailedCancellationReturnsFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_, _ = w.Write(testutil.Fixture(t, "accepted"))
			return
		}
		_, _ = w.Write([]byte(`{"runId":"` + testutil.RunID + `","state":"FAILED","error":{"code":"PROVIDER_FAILURE","message":"Provider rejected cancellation","correlationId":"trace"}}`))
	}))
	defer server.Close()
	code, out, err := invoke(t, server.URL, []string{"runs", "cancel", "-i", testutil.RunID, "--wait"}, "")
	if code != 8 || out != "" || !strings.Contains(err, "PROVIDER_FAILURE") {
		t.Fatalf("%d %s %s", code, out, err)
	}
}
