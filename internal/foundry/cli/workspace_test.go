package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestWorkspaceList(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"table", nil, "NAME\tID\tSTATE\tDESTINATION\nalpha\ta\tREADY\teast\nzebra\tz\tFAILED\twest\n"},
		{"no headers", []string{"--no-headers"}, "alpha\ta\tREADY\teast\nzebra\tz\tFAILED\twest\n"},
		{"csv", []string{"--csv"}, "NAME,ID,STATE,DESTINATION\r\nalpha,a,READY,east\r\nzebra,z,FAILED,west\r\n"},
		{"template", []string{"--format", "{{.name}}:{{.id}}"}, "alpha:a\nzebra:z\n"},
		{"descending", []string{"--sort-by=-name", "--format", "{{.id}}"}, "z\na\n"},
		{"snake case", []string{"--sort-by=-destination_name", "--format", "{{.id}}"}, "z\na\n"},
		{"json", []string{"--json"}, ""},
		{"selectors do not filter", []string{"--target", "missing", "--workspace-id", "other", "--format", "{{.id}}"}, "a\nz\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(workspaceListHandler(t, &calls))
			defer server.Close()
			code, out, stderr := invoke(t, server.URL, append([]string{"workspace", "list"}, tc.args...), "")
			if code != 0 || stderr != "" || calls.Load() != 2 {
				t.Fatalf("exit=%d calls=%d stdout=%s stderr=%s", code, calls.Load(), out, stderr)
			}
			if strings.Contains(tc.want, "\t") {
				out = testutil.TableText(t, out)
			}
			if tc.name == "json" {
				var items []foundry.Workspace
				if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 2 || items[0].ID != "a" || items[1].State != "FAILED" || items[0].DestinationName != "east" {
					t.Fatalf("JSON: %s: %v", out, err)
				}
			} else if out != tc.want {
				t.Fatalf("want %q, got %q", tc.want, out)
			}
		})
	}
}

func workspaceListHandler(t *testing.T, calls *atomic.Int32) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != foundryurl.Paths().Workspaces().EscapedPath() || r.URL.Query().Has(foundryurl.QueryLimit) {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		page := foundry.Page[foundry.Workspace]{Items: []foundry.Workspace{{ID: "z", Name: "zebra", State: "FAILED", DestinationName: "west"}}, NextCursor: "next"}
		if r.URL.Query().Get(foundryurl.QueryAfter) == "next" {
			page = foundry.Page[foundry.Workspace]{Items: []foundry.Workspace{{ID: "a", Name: "alpha", State: "READY", DestinationName: "east"}}}
		}
		_ = json.NewEncoder(w).Encode(page)
	}
}

func TestWorkspaceListEmptyAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name, body, message string
		status, exit        int
	}{
		{"empty", `{"items":[]}`, "", 200, 0},
		{"denied", `{"message":"Access denied"}`, "Access denied", 403, 5},
		{"invalid response", `{`, "", 200, 1},
		{"repeated cursor", `{"items":[{"id":"a"}],"nextCursor":"same"}`, "repeated pagination cursor", 200, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			code, out, stderr := invoke(t, server.URL, []string{"workspace", "list", "--json"}, "")
			if code != tc.exit || !strings.Contains(stderr, tc.message) {
				t.Fatalf("exit=%d stdout=%s stderr=%s", code, out, stderr)
			}
			if (tc.exit == 0 && out != "[]\n") || (tc.exit != 0 && out != "") {
				t.Fatalf("unexpected output: %q", out)
			}
		})
	}
}

func TestWorkspaceListValidationAndDiscovery(t *testing.T) {
	for _, args := range [][]string{
		{"workspace", "list", "extra"},
		{"workspace", "list", "--sort-by", "missing"},
		{"workspace", "list", "--json", "--csv"},
	} {
		code, out, stderr := invoke(t, "", args, "")
		if code != 2 || out != "" || strings.Contains(stderr, "foundry-url") {
			t.Fatalf("args=%v exit=%d stdout=%s stderr=%s", args, code, out, stderr)
		}
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--help"}, "workspace"},
		{[]string{"workspace", "--help"}, "list"},
		{[]string{"workspace", "list", "--help"}, "--sort-by"},
		{[]string{"__complete", "workspace", ""}, "list"},
	} {
		code, out, stderr := invoke(t, "", tc.args, "")
		if code != 0 || !strings.Contains(out, tc.want) {
			t.Fatalf("args=%v exit=%d stdout=%s stderr=%s", tc.args, code, out, stderr)
		}
	}
}
