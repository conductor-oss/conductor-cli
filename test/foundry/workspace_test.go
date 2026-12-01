//go:build integration

package integration

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/google/uuid"
)

func (c *contractCLI) checkWorkspace(id, destination string) {
	c.t.Helper()
	var workspaces []foundry.Workspace
	c.mustRun(&workspaces, "workspace", "list")
	for _, workspace := range workspaces {
		if workspace.ID == id {
			if workspace.Name == "" || workspace.State != "READY" || workspace.DestinationName != destination {
				c.t.Fatalf("unexpected workspace: %+v", workspace)
			}
			return
		}
	}
	c.t.Fatalf("deployment workspace %s missing from workspace list: %+v", id, workspaces)
}

func TestWorkspaceTargets(t *testing.T) {
	endpoint, binary := wiremock(t), buildBinary(t)
	for _, tc := range []struct {
		name string
		args []string
		env  []string
	}{
		{name: "target name", args: []string{"--target", "demo"}},
		{name: "target ID", args: []string{"--target", "workspace"}},
		{name: "workspace ID flag", args: []string{"--workspace-id", "workspace"}},
		{name: "workspace ID environment", env: []string{"FOUNDRY_WORKSPACE_ID=workspace"}},
		{name: "matching selectors", env: []string{"FOUNDRY_TARGET=demo", "FOUNDRY_WORKSPACE_ID=workspace"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := newWiremockFixture(t, endpoint, "target-test")
			env := binaryEnv(t, settings["FOUNDRY_INTEG_URL"])
			for _, key := range []string{"FOUNDRY_CONDUCTOR_URL", "FOUNDRY_TOKEN"} {
				env = append(env, key+"="+settings[key])
			}
			env = append(env, tc.env...)
			args := append([]string{"--json", "deploy", "--name", "target-test", "--archive", settings["FOUNDRY_INTEG_ARCHIVE"], "--wait"}, tc.args...)
			got := runBinary(t, binary, env, args)
			var created core.Created
			if got.code != 0 || json.Unmarshal([]byte(got.stdout), &created) != nil || created.ID != testutil.DeploymentID {
				t.Fatalf("create: exit=%d stdout=%s stderr=%s", got.code, got.stdout, got.stderr)
			}
			got = runBinary(t, binary, env, []string{"--json", "--target", "workspace", "get", "--name", "target-test"})
			var detail core.Detail
			if got.code != 0 || json.Unmarshal([]byte(got.stdout), &detail) != nil || detail.Sandbox.Workspace != "workspace" {
				t.Fatalf("name lookup: exit=%d stdout=%s stderr=%s", got.code, got.stdout, got.stderr)
			}
			checkWorkspaceListAndDelete(t, binary, env, "workspace")
		})
	}
}

func checkWorkspaceListAndDelete(t *testing.T, binary string, env []string, target string) {
	t.Helper()
	got := runBinary(t, binary, env, []string{"--json", "--target", target, "list"})
	var items []core.Sandbox
	if got.code != 0 || json.Unmarshal([]byte(got.stdout), &items) != nil || len(items) != 2 {
		t.Fatalf("list: exit=%d stdout=%s stderr=%s", got.code, got.stdout, got.stderr)
	}
	for _, item := range items {
		if item.Workspace != "workspace" {
			t.Fatalf("listed workspace=%q, want workspace ID", item.Workspace)
		}
	}
	identifier := "target-test"
	selectorFlag := "--name"
	if target == "workspace" {
		identifier = testutil.DeploymentID
		selectorFlag = "--identifier"
	}
	got = runBinary(t, binary, env, []string{"--json", "--target", target, "delete", selectorFlag, identifier, "--yes", "--wait"})
	var deleted core.Accepted
	if got.code != 0 || json.Unmarshal([]byte(got.stdout), &deleted) != nil || deleted.ID != testutil.DeploymentID || deleted.State != "SUCCEEDED" {
		t.Fatalf("delete: exit=%d stdout=%s stderr=%s", got.code, got.stdout, got.stderr)
	}
}

func TestWorkspaceSelection(t *testing.T) {
	endpoint, binary := wiremock(t), buildBinary(t)
	archive := filepath.Join(testutil.Root(), "fixtures/archive/app.zip")
	for _, tc := range []struct {
		name, explicit, message string
		items                   []any
		secondPage              bool
		status, exit, requests  int
	}{
		{name: "none", items: []any{}, status: 200, exit: 2, requests: 1, message: "no accessible workspaces"},
		{name: "multiple across pages", items: []any{map[string]string{"id": "first"}}, secondPage: true, status: 200, exit: 2, requests: 2, message: "multiple accessible workspaces"},
		{name: "access denied", status: 403, exit: 5, requests: 1, message: "Access denied"},
		{name: "explicit bypasses discovery", explicit: "workspace", status: 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, operation := range workspaceOperations(tc.explicit) {
				t.Run(operation, func(t *testing.T) {
					f := &wiremockFixture{t: t, server: endpoint, prefix: testurl.Paths().Workspace(uuid.NewString()).EscapedPath(), token: uniqueToken(t)}
					f.artifacts()
					f.stub(f.request("GET", foundryurl.Paths().Deployments().EscapedPath()), 200, map[string]any{"items": []any{}}, "", "", 2)
					body := map[string]any{"items": tc.items, "message": "Access denied"}
					request := f.request("GET", foundryurl.Paths().Workspaces().EscapedPath())
					request["queryParameters"] = map[string]any{foundryurl.QueryAfter: map[string]bool{"absent": true}, foundryurl.QueryLimit: map[string]bool{"absent": true}}
					if tc.secondPage {
						body["nextCursor"] = "second"
						next := f.request("GET", foundryurl.Paths().Workspaces().EscapedPath())
						next["queryParameters"] = map[string]any{foundryurl.QueryAfter: map[string]string{"equalTo": "second"}, foundryurl.QueryLimit: map[string]bool{"absent": true}}
						f.stub(next, 200, map[string]any{"items": []any{map[string]string{"id": "second"}}}, "", "", 2)
					}
					f.stub(request, tc.status, body, "", "", 2)
					args := []string{"--json", "artifact", "upload", "--archive", archive}
					if operation == "deploy" {
						args = []string{"--json", "deploy", "--task-def-names", "conductor_foundry_integration", "--name", "new", "--archive", archive, "--target", "default"}
					}
					if tc.explicit != "" {
						args = append(args, "--workspace-id", tc.explicit)
					}
					got := runBinary(t, binary, tokenEnv(t, testutil.AppendPath(t, endpoint, f.prefix), f.token), args)
					wantExit, message := tc.exit, tc.message
					if operation == "deploy" && tc.status == 200 {
						wantExit, message = 3, "workspace not found: default"
					}
					if got.code != wantExit || !strings.Contains(got.stderr, message) {
						t.Fatalf("exit=%d stdout=%s stderr=%s", got.code, got.stdout, got.stderr)
					}
					tickets := 0
					if tc.explicit != "" {
						tickets = 1
					}
					for _, check := range []struct {
						method, path string
						want         int
					}{{"GET", foundryurl.Paths().Workspaces().EscapedPath(), tc.requests}, {"POST", foundryurl.Paths().GenerateUploadURL().EscapedPath(), tickets}, {"POST", foundryurl.Paths().Deployments().EscapedPath(), 0}} {
						if got := wiremockRequestCount(t, endpoint, check.method, testutil.AppendPath(t, f.prefix, check.path), f.token); got != check.want {
							t.Errorf("%s %s requests=%d; want %d", check.method, check.path, got, check.want)
						}
					}
				})
			}
		})
	}
}

func workspaceOperations(explicit string) []string {
	if explicit != "" {
		return []string{"upload"}
	}
	return []string{"upload", "deploy"}
}
