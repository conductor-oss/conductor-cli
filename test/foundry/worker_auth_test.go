//go:build integration

package integration

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/google/uuid"
)

func TestCreateWorkerAuthentication(t *testing.T) {
	endpoint, binary := wiremock(t), buildBinary(t)
	for _, tc := range []struct {
		name, mode, rejection, hint string
		anonymous                   bool
		taskNames                   bool
	}{
		{name: "default none"},
		{name: "explicit managed", mode: "managed", taskNames: true},
		{name: "mixed case managed", mode: "MaNaGeD", taskNames: true},
		{name: "none with Foundry authentication", mode: "none"},
		{name: "none with explicit task names", mode: "none", taskNames: true},
		{name: "upper case none", mode: "NONE"},
		{name: "managed viewer denied", mode: "managed", taskNames: true, rejection: "Forbidden", hint: "EDITOR"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &wiremockFixture{t: t, server: endpoint, prefix: testurl.Paths().WorkerAuth(uuid.NewString()).EscapedPath()}
			if !tc.anonymous {
				f.token = uniqueToken(t)
			}
			f.artifacts()
			f.stub(f.request("GET", foundryurl.Paths().Deployments().EscapedPath()), 200, map[string]any{"items": []any{}}, "", "", 2)
			configuration := map[string]any{}
			if tc.taskNames {
				configuration["taskDefNames"] = []string{"invoice", "receipt", "shipping"}
			}
			kind := "TOOL"
			if strings.EqualFold(tc.mode, "managed") {
				kind = "WORKER"
				configuration["workerAuthentication"] = "MANAGED"
			}
			request := f.request("POST", foundryurl.Paths().Deployments().EscapedPath())
			if tc.anonymous {
				request["headers"] = map[string]any{"Authorization": map[string]bool{"absent": true}}
			}
			request["bodyPatterns"] = []any{map[string]any{"equalToJson": map[string]any{
				"name": "worker-auth-test", "kind": kind, "artifactId": "0199a013-0001-7000-8000-000000000004",
				"workspaceId": "workspace", "configuration": configuration,
			}}}
			if tc.rejection != "" {
				f.stub(request, 403, map[string]string{"code": "FORBIDDEN", "message": tc.rejection, "correlationId": "worker-auth-trace"}, "", "", 2)
			} else {
				f.stub(request, 202, fixtureObject(t, "accepted"), "", "", 2)
				f.polling(fixtureObject(t, "run"))
			}
			env := append(binaryEnv(t, testutil.AppendPath(t, endpoint, f.prefix)), "FOUNDRY_WORKSPACE_ID=workspace")
			if f.token != "" {
				env = append(env, "FOUNDRY_TOKEN="+f.token)
			}
			args := []string{"--json", "deploy", "--wait", "--name", "worker-auth-test", "--archive", filepath.Join(testutil.Root(), "fixtures/archive/app.zip")}
			if tc.taskNames {
				args = append(args, "--task-def-names", "invoice,receipt", "--task-def-names", "shipping")
			}
			if tc.mode != "" {
				args = append(args, "--worker-auth", tc.mode)
			}
			got := runBinary(t, binary, env, args)
			checkWorkerAuthenticationResult(t, got, tc.rejection, tc.hint)
			if count := wiremockRequestCount(t, endpoint, "POST", testutil.AppendPath(t, f.prefix, foundryurl.Paths().Deployments().EscapedPath()), f.token); count != 1 {
				t.Fatalf("deployment requests=%d, want 1", count)
			}
		})
	}
}

func checkWorkerAuthenticationResult(t *testing.T, got binaryResult, rejection, hint string) {
	t.Helper()
	if rejection != "" {
		checkErrorEnvelope(t, got, 5, "authentication", "FORBIDDEN", "HTTP 403: "+rejection, "worker-auth-trace")
		if !strings.Contains(got.stderr, hint) {
			t.Fatalf("missing guidance %q: %s", hint, got.stderr)
		}
		return
	}
	var created core.Created
	if got.code != 0 || json.Unmarshal([]byte(got.stdout), &created) != nil || created.ID != testutil.DeploymentID || created.State != "SUCCEEDED" {
		t.Fatalf("create: exit=%d stdout=%s stderr=%s", got.code, got.stdout, got.stderr)
	}
}
