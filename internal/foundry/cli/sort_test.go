package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/ordering"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestSortKeysAndTypes(t *testing.T) {
	stamp := time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC)
	items := []core.Sandbox{
		{Identifier: "second", CreatedAt: stamp, State: "READY", LatestRun: &foundry.RunSummary{RunID: "b"}},
		{Identifier: "third", CreatedAt: stamp.Add(time.Second), State: "READY", LatestRun: &foundry.RunSummary{RunID: "c"}},
		{Identifier: "first", CreatedAt: stamp.Add(-time.Second), State: "FAILED", LatestRun: &foundry.RunSummary{RunID: "a"}},
		{Identifier: "missing", State: "READY"},
	}
	for _, tc := range []struct {
		fields string
		want   []string
	}{
		{"-createdAt", []string{"third", "second", "first", "missing"}},
		{"-created_at", []string{"third", "second", "first", "missing"}},
		{"created_at", []string{"first", "second", "third", "missing"}},
		{"state,-createdAt", []string{"first", "third", "second", "missing"}},
		{"state,-created_at", []string{"first", "third", "second", "missing"}},
		{"latestRun.runId", []string{"first", "second", "third", "missing"}},
		{"-latest_run.run_id", []string{"third", "second", "first", "missing"}},
		{"state", []string{"first", "second", "third", "missing"}},
	} {
		t.Run(tc.fields, func(t *testing.T) {
			order, err := ordering.Parse(core.Sandbox{}, tc.fields)
			if err != nil {
				t.Fatal(err)
			}
			ordered := slices.Clone(items)
			if err := order.Apply(ordered); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, item := range ordered {
				got = append(got, item.Identifier)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
	order, err := ordering.Parse(core.Version{}, "active,-version")
	if err != nil {
		t.Fatal(err)
	}
	versions := []core.Version{{Version: 2}, {Version: 10}, {Version: 100, Active: true}}
	if err := order.Apply(versions); err != nil || versions[0].Version != 10 || versions[1].Version != 2 || versions[2].Version != 100 {
		t.Fatalf("numeric/boolean sort: %+v: %v", versions, err)
	}
}

func TestSortUsesFullTimestampPrecision(t *testing.T) {
	stamp := time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC)
	items := []foundry.Run{
		{RunID: "second", CreatedAt: stamp.Add(200 * time.Millisecond)},
		{RunID: "first", CreatedAt: stamp.Add(100 * time.Millisecond)},
		{RunID: "third", CreatedAt: stamp.In(time.FixedZone("offset", -7*3600)).Add(time.Second)},
	}
	order, err := ordering.Parse(foundry.Run{}, "created_at")
	if err != nil {
		t.Fatal(err)
	}
	if err := order.Apply(items); err != nil || items[0].RunID != "first" || items[1].RunID != "second" || items[2].RunID != "third" {
		t.Fatalf("timestamp order: %+v: %v", items, err)
	}
}

func TestInvalidSortBeforeRequests(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("invalid sorting made a request")
	}))
	defer server.Close()
	for _, fields := range []string{"", "unknown", "createdAt,", "createdAt,-created_at", "tags", "latestRun", "latest_run.stages.state", "+identifier"} {
		code, out, stderr := invoke(t, server.URL, []string{"list", "--sort-by=" + fields, "--json"}, "")
		if code != 2 || out != "" || !json.Valid([]byte(stderr)) || !strings.Contains(stderr, "--sort-by") {
			t.Fatalf("%q: exit=%d out=%s stderr=%s", fields, code, out, stderr)
		}
	}
	code, _, stderr := invoke(t, server.URL, []string{"runs", "list", "--sort-by=identifier"}, "")
	if code != 2 || !strings.Contains(stderr, "available fields:") {
		t.Fatalf("run fields: %d %s", code, stderr)
	}
}

func TestSortAcrossPagesAndFormats(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != foundryurl.Paths().Runs().EscapedPath() || r.URL.Query().Get(foundryurl.QueryResourceID) != testutil.DeploymentID {
			t.Errorf("request: %s", r.URL)
		}
		first := r.URL.Query().Get(foundryurl.QueryAfter) == ""
		var items []any
		next := ""
		if first {
			items, next = []any{map[string]any{"runId": "older", "createdAt": "2026-10-01T12:00:00Z", "state": "SUCCEEDED"}}, "page2"
		} else {
			if r.URL.Query().Get(foundryurl.QueryAfter) != "page2" {
				t.Error("wrong cursor")
			}
			items = []any{map[string]any{"runId": "newer", "createdAt": "2026-10-02T12:00:00Z", "state": "RUNNING", "stages": []any{
				map[string]string{"stageId": "stage-a"}, map[string]string{"stageId": "stage-b"},
			}}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items, "nextCursor": next})
	}))
	defer server.Close()
	for _, format := range [][]string{{"--json"}, {"--csv"}, {"--format={{.runId}}"}, {"--format=table {{.runId}}"}, {}} {
		for _, sortArgs := range [][]string{nil, {"--sort-by=-createdAt"}, {"--sort-by=-created_at"}} {
			args := append([]string{"runs", "list", "--resource-id", testutil.DeploymentID}, sortArgs...)
			args = append(args, format...)
			code, out, stderr := invoke(t, server.URL, args, "")
			if code != 0 || !strings.Contains(out, "newer") || strings.Index(out, "older") < strings.Index(out, "newer") {
				t.Fatalf("%v: exit=%d out=%s stderr=%s", args, code, out, stderr)
			}
			if slices.Contains(format, "--json") && !json.Valid([]byte(out)) {
				t.Fatal("sorting changed JSON structure")
			}
		}
	}
	if requests.Load() != 30 {
		t.Fatalf("requests=%d, want 30", requests.Load())
	}
}

func TestSortCompletionAndCommandScope(t *testing.T) {
	for _, field := range []string{"createdAt", "created_at", "state,-created_at"} {
		code, out, stderr := invoke(t, "", []string{"__complete", "list", "--sort-by", field}, "")
		if code != 0 || !strings.Contains(out, field) {
			t.Fatalf("completion %q: %d %s %s", field, code, out, stderr)
		}
	}
	for _, args := range [][]string{{"get", "--help"}, {"delete", "--help"}, {"runs", "get", "--help"}} {
		code, out, stderr := invoke(t, "", args, "")
		if code != 0 || strings.Contains(out, "sort-by") {
			t.Fatalf("sorting exposed outside collections: %v: %d %s %s", args, code, out, stderr)
		}
	}
}

func TestSnakeCaseSortKeysNormalize(t *testing.T) {
	order, err := ordering.Parse(core.Sandbox{}, "created_at,-latest_run.run_id")
	if err != nil || order.String() != "createdAt,-latestRun.runId" {
		t.Fatalf("normalized keys: %+v: %v", order, err)
	}
	var out strings.Builder
	code := Run(context.Background(), []string{"list", "--sort-by=created_at", "--help"}, Streams{Out: &out, Err: &out}, nil)
	if code != 0 || !strings.Contains(out.String(), "camelCase or snake_case") {
		t.Fatalf("help: %d %s", code, out.String())
	}
}
