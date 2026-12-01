package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestListPassesNameFiltersThroughAllPages(t *testing.T) {
	for _, tc := range []struct {
		name       string
		ignoreCase bool
	}{
		{"demo", false}, {"demo*", false}, {"DEMO*", true}, {`demo\*_%?!`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var pages, runs atomic.Int32
			server := httptest.NewServer(listPageHandler(t, tc.name, tc.ignoreCase, true, &pages, &runs))
			defer server.Close()
			args := []string{"list", "--name", tc.name, "--status", "ready", "--json"}
			if tc.ignoreCase {
				args = append(args, "--ignore-case")
			}
			code, out, stderr := invoke(t, server.URL, args, "")
			var items []core.Sandbox
			if code != 0 || json.Unmarshal([]byte(out), &items) != nil || len(items) != 2 || pages.Load() != 2 || runs.Load() != 0 {
				t.Fatalf("exit=%d pages=%d runs=%d stdout=%s stderr=%s", code, pages.Load(), runs.Load(), out, stderr)
			}
			if items[0].LatestRun == nil || items[0].LatestRun.RunID != "latest" || items[0].LatestRun.State != "FAILED" || items[0].LatestRun.StatusURL != foundryurl.Paths().Run("latest").String() || items[1].LatestRun != nil {
				t.Fatalf("latest run summaries: %s", out)
			}
		})
	}
}

func listPageHandler(t *testing.T, name string, ignoreCase, withResources bool, pages, runs *atomic.Int32) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		query := r.URL.Query()
		if r.URL.Path == foundryurl.Paths().Runs().EscapedPath() {
			runs.Add(1)
			t.Errorf("list fetched run history: %s", r.URL)
			_, _ = w.Write([]byte(`{"items":[]}`))
			return
		}
		pages.Add(1)
		wantResources := ""
		if withResources {
			wantResources = "true"
		}
		if query.Get(foundryurl.QueryWithResources) != wantResources || query.Has(testurl.QueryWithoutResources) {
			t.Errorf("unexpected resource query: %s", r.URL.RawQuery)
		}
		wantCase := ""
		if ignoreCase {
			wantCase = "true"
		}
		if query.Get(foundryurl.QueryName) != name || query.Get(foundryurl.QueryIgnoreCase) != wantCase || query.Has(foundryurl.QueryKind) {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		if query.Get(foundryurl.QueryAfter) == "" {
			_, _ = fmt.Fprintf(w, `{"items":[{"id":"first","name":"server-result-a","kind":"WORKER","observed":{"state":"READY"},"latestRun":{"runId":"latest","action":"STOP","state":"FAILED","createdAt":"2026-10-01T00:00:00Z","updatedAt":"2026-10-01T00:01:00Z","statusUrl":%q}},{"id":"excluded","name":"server-result-x","kind":"WORKER","observed":{"state":"FAILED"}}],"nextCursor":"next page"}`, foundryurl.Paths().Run("latest").String())
			return
		}
		if query.Get(foundryurl.QueryAfter) != "next page" {
			t.Errorf("unexpected cursor: %s", query.Get(foundryurl.QueryAfter))
		}
		_, _ = w.Write([]byte(`{"items":[{"id":"second","latestRun":null,"name":"server-result-b","kind":"WORKER","observed":{"state":"READY"}}]}`))
	}
}

func TestListReportsBackendPatternValidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get(foundryurl.QueryName) != `demo\` {
			t.Errorf("pattern changed: %s", r.URL)
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":"INVALID_REQUEST","category":"VALIDATION","message":"Name pattern has an incomplete escape","retryable":false}`))
	}))
	defer server.Close()
	code, _, stderr := invoke(t, server.URL, []string{"list", "--name", `demo\`}, "")
	if code != 2 || !strings.Contains(stderr, "Name pattern has an incomplete escape") {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
}

func TestSearchRemovedAndListHasNoWaitFlag(t *testing.T) {
	for _, args := range [][]string{{"search"}, {"list", "--wait"}} {
		code, _, stderr := invoke(t, "", args, "")
		if code != 2 || !strings.Contains(stderr, "unknown") {
			t.Fatalf("exit=%d stderr=%s", code, stderr)
		}
	}
	code, out, stderr := invoke(t, "", []string{"--help"}, "")
	if code != 0 || strings.Contains(out, "search") {
		t.Fatalf("exit=%d stdout=%s stderr=%s", code, out, stderr)
	}
}

func TestDeployPreflightEscapesLiteralName(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != foundryurl.Paths().Deployments().EscapedPath() || r.URL.Query().Get(foundryurl.QueryName) != `demo\*\?\\_%` {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		if r.URL.Query().Has(foundryurl.QueryWithResources) || r.URL.Query().Has(testurl.QueryWithoutResources) {
			t.Errorf("name lookup requested resources: %s", r.URL)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]string{{"id": testutil.DeploymentID, "name": `demo*?\_%`, "kind": "WORKER"}}})
	}))
	defer server.Close()
	code, _, stderr := invoke(t, server.URL, []string{"deploy", "--task-def-names", "conductor_foundry_integration", "--name", `demo*?\_%`, "--archive", "missing.zip"}, "")
	if code != 4 || !strings.Contains(stderr, "name already exists") {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
}

func TestListWithoutResourcesPassesOptionThroughEveryPage(t *testing.T) {
	var pages, runs atomic.Int32
	server := httptest.NewServer(listPageHandler(t, "demo", false, false, &pages, &runs))
	defer server.Close()
	code, out, stderr := invoke(t, server.URL, []string{"list", "--name", "demo", "--status", "ready", "--without-resources"}, "")
	if code != 0 || pages.Load() != 2 || strings.Contains(out, "RESOURCE") || len(strings.Split(strings.TrimSpace(testutil.TableText(t, out)), "\n")) != 3 {
		t.Fatalf("exit=%d pages=%d out=%s stderr=%s", code, pages.Load(), out, stderr)
	}
}
