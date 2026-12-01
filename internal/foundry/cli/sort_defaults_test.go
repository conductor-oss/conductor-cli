package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/render"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/spf13/cobra"
)

func TestCollectionDefaultSorting(t *testing.T) {
	old := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	newer := old.Add(time.Hour)
	for _, tc := range []struct {
		command string
		items   any
		want    any
	}{
		{
			command: "list",
			items:   []core.Sandbox{{Identifier: "zebra"}, {Identifier: "alpha"}, {Identifier: "middle"}},
			want:    []core.Sandbox{{Identifier: "alpha"}, {Identifier: "middle"}, {Identifier: "zebra"}},
		},
		{
			command: "runs",
			items: []foundry.Run{
				{RunID: "older", CreatedAt: old}, {RunID: "missing"},
				{RunID: "z", CreatedAt: newer}, {RunID: "a", CreatedAt: newer},
			},
			want: []foundry.Run{
				{RunID: "a", CreatedAt: newer}, {RunID: "z", CreatedAt: newer},
				{RunID: "older", CreatedAt: old}, {RunID: "missing"},
			},
		},
		{
			command: "list-versions",
			items:   []core.Version{{Version: 2, CreatedAt: newer}, {Version: 1, Active: true}, {Version: 10, CreatedAt: old}},
			want:    []core.Version{{Version: 10, CreatedAt: old}, {Version: 2, CreatedAt: newer}, {Version: 1, Active: true}},
		},
		{
			command: "list-snapshots",
			items: []core.Snapshot{
				{Name: "older", CreatedAt: old}, {Name: "zebra", CreatedAt: newer},
				{Name: "missing"}, {Name: "alpha", CreatedAt: newer},
			},
			want: []core.Snapshot{
				{Name: "alpha", CreatedAt: newer}, {Name: "zebra", CreatedAt: newer},
				{Name: "older", CreatedAt: old}, {Name: "missing"},
			},
		},
	} {
		t.Run(tc.command, func(t *testing.T) {
			cmd := &cobra.Command{Use: tc.command}
			sample := sortSample(tc.command)
			var value string
			addSortFlag(cmd, sample, &value)
			order, err := resolveSort(cmd, sample, value)
			if err != nil {
				t.Fatal(err)
			}
			if err := order.Apply(tc.items); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(tc.items, tc.want) {
				t.Fatalf("default order: got %+v, want %+v", tc.items, tc.want)
			}
		})
	}
}

func TestExplicitSortReplacesCollectionDefault(t *testing.T) {
	cmd := &cobra.Command{Use: "list"}
	var value string
	addSortFlag(cmd, core.Sandbox{}, &value)
	if err := cmd.Flags().Set("sort-by", "state"); err != nil {
		t.Fatal(err)
	}
	order, err := resolveSort(cmd, core.Sandbox{}, value)
	if err != nil {
		t.Fatal(err)
	}
	items := []core.Sandbox{{Identifier: "zebra", State: "READY"}, {Identifier: "alpha", State: "READY"}}
	if err := order.Apply(items); err != nil || items[0].Identifier != "zebra" {
		t.Fatalf("default identifier order affected explicit ties: %+v: %v", items, err)
	}
}

func TestTagsDefaultToKeyOrder(t *testing.T) {
	for _, mode := range []render.Mode{{}, {Options: render.Options{CSV: true}}, {Options: render.Options{JSON: true}}} {
		var out strings.Builder
		if err := render.Result(&out, map[string]string{"zebra": "last", "alpha": "first", "middle": "second"}, mode); err != nil {
			t.Fatal(err)
		}
		if strings.Index(out.String(), "alpha") > strings.Index(out.String(), "middle") || strings.Index(out.String(), "middle") > strings.Index(out.String(), "zebra") {
			t.Fatalf("tag key order: %s", out.String())
		}
	}
}

func TestBatchCommandsHaveNoCollectionDefault(t *testing.T) {
	for _, command := range []string{"get", "status", "start", "stop", "scale", "delete"} {
		cmd := &cobra.Command{Use: command}
		order, err := resolveSort(cmd, sortSample(command), "")
		if err != nil || order != nil {
			t.Fatalf("batch %s inherited sorting: %v %v", command, order, err)
		}
	}
}

func TestDefaultSortingPreservesBatchInputOrder(t *testing.T) {
	zebra := foundry.Deployment{ID: testutil.DeploymentID, Name: "zebra", Kind: "WORKER"}
	alpha := foundry.Deployment{ID: "0199a013-0001-7000-8000-000000000099", Name: "alpha", Kind: "WORKER"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case foundryurl.Paths().Deployments().EscapedPath():
			_ = json.NewEncoder(w).Encode(foundry.Page[foundry.Deployment]{Items: []foundry.Deployment{zebra, alpha}})
		case foundryurl.Paths().Deployment(zebra.ID).EscapedPath():
			_ = json.NewEncoder(w).Encode(zebra)
		case foundryurl.Paths().Deployment(alpha.ID).EscapedPath():
			_ = json.NewEncoder(w).Encode(alpha)
		case foundryurl.Paths().Runs().EscapedPath():
			_ = json.NewEncoder(w).Encode(foundry.Page[foundry.Run]{Items: []foundry.Run{}})
		default:
			t.Errorf("unexpected request: %s", r.URL)
		}
	}))
	defer server.Close()
	code, out, stderr := invoke(t, server.URL, []string{"get", "--name", "-", "--json"}, "zebra\nalpha\n")
	var details []core.Detail
	if code != 0 || json.Unmarshal([]byte(out), &details) != nil || len(details) != 2 || details[0].Sandbox.Identifier != "zebra" || details[1].Sandbox.Identifier != "alpha" {
		t.Fatalf("batch order: %d %s %s", code, out, stderr)
	}
}

func TestListResourcesKeepDeploymentOrderThenBackendResourceOrder(t *testing.T) {
	deployments := []foundry.Deployment{
		{ID: "z", Name: "zebra", Kind: "WORKER", ResourcesStatus: "COMPLETE", Resources: []foundry.DeploymentResource{{Name: "pod-a", Kind: "POD", State: "READY"}}},
		{ID: "a", Name: "alpha", Kind: "WORKER", ResourcesStatus: "TRUNCATED", ResourcesObservedAt: "2026-10-01T00:00:00Z", Resources: []foundry.DeploymentResource{{Name: "pod-b", Kind: "POD", State: "READY"}, {Name: "pod-z", Kind: "POD", State: "PROVISIONING"}}},
		{ID: "m", Name: "middle", Kind: "WORKER", ResourcesStatus: "UNKNOWN"},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == foundryurl.Paths().Runs().EscapedPath() {
			_, _ = w.Write([]byte(`{"items":[]}`))
			return
		}
		if r.URL.Query().Get(foundryurl.QueryAfter) == "" {
			items := deployments[:1]
			_ = json.NewEncoder(w).Encode(foundry.Page[foundry.Deployment]{Items: items, NextCursor: "next"})
			return
		}
		_ = json.NewEncoder(w).Encode(foundry.Page[foundry.Deployment]{Items: deployments[1:]})
	}))
	defer server.Close()
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"default", nil, []string{"alpha/pod-b", "alpha/pod-z", "middle/-", "zebra/pod-a"}},
		{"descending", []string{"--sort-by=-identifier"}, []string{"zebra/pod-a", "middle/-", "alpha/pod-b", "alpha/pod-z"}},
		{"explicit ties preserve API order", []string{"--sort-by=kind"}, []string{"zebra/pod-a", "alpha/pod-b", "alpha/pod-z", "middle/-"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, stderr := invoke(t, server.URL, append([]string{"list", "--no-headers"}, tc.args...), "")
			if code != 0 {
				t.Fatalf("exit=%d stderr=%s", code, stderr)
			}
			var got []string
			for line := range strings.SplitSeq(strings.TrimSpace(testutil.TableText(t, out)), "\n") {
				cells := strings.Split(line, "\t")
				got = append(got, cells[0]+"/"+cells[3])
				wantStatus := map[string]string{"alpha": "TRUNCATED", "middle": "UNKNOWN", "zebra": "COMPLETE"}[cells[0]]
				if cells[6] != wantStatus {
					t.Fatalf("resource list status=%s want=%s", cells[6], wantStatus)
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("rows=%v want=%v", got, tc.want)
			}
		})
	}
	code, out, stderr := invoke(t, server.URL, []string{"list", "--json"}, "")
	var items []core.Sandbox
	if code != 0 || json.Unmarshal([]byte(out), &items) != nil || len(items) != 3 || len(items[0].Resources) != 2 || !reflect.DeepEqual([]string{items[0].ResourcesStatus, items[0].ResourcesObservedAt}, []string{"TRUNCATED", "2026-10-01T00:00:00Z"}) {
		t.Fatalf("nested JSON: exit=%d out=%s stderr=%s", code, out, stderr)
	}
}
