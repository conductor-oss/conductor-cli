//go:build integration

package integration

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

const workspaceProfileID = "0199a013-0001-7000-8000-000000000031"

func workspaceCreateArgs() []string {
	return []string{"workspace", "create", "--name", "demo", "--profile-id", workspaceProfileID, "--profile-version", "2", "--destination-name", "local-k8s"}
}

func TestWorkspaceCreate(t *testing.T) {
	endpoint, binary := wiremock(t), buildBinary(t)
	for _, description := range []string{"", "Development workspace"} {
		t.Run(description, func(t *testing.T) {
			token := uniqueToken(t)
			body := map[string]any{
				"name": "demo", "profile": map[string]any{"id": workspaceProfileID, "version": 2}, "destinationName": "local-k8s",
			}
			if description != "" {
				body["description"] = description
			}
			request := wiremockRequest(http.MethodPost, foundryurl.Paths().Workspaces().EscapedPath(), token)
			encoded, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			request["bodyPatterns"] = []any{map[string]any{"equalToJson": string(encoded)}}
			var response map[string]any
			if err := json.Unmarshal(testutil.Fixture(t, "workspace-created"), &response); err != nil {
				t.Fatal(err)
			}
			response["description"] = description
			wiremockStub(t, endpoint, map[string]any{
				"priority": 1, "request": request,
				"response": map[string]any{"status": 201, "jsonBody": response, "headers": map[string]string{"Content-Type": "application/json"}},
			})
			args := append(workspaceCreateArgs(), "--json", "--description", description)
			got := runBinary(t, binary, tokenEnv(t, endpoint, token), args)
			checkWorkspaceCreated(t, got, description)
			for _, route := range []struct {
				method, path string
				count        int
			}{{"POST", foundryurl.Paths().Workspaces().EscapedPath(), 1}, {"GET", foundryurl.Paths().Workspaces().EscapedPath(), 0}, {"GET", foundryurl.Paths().Runs().EscapedPath(), 0}} {
				if count := wiremockRequestCount(t, endpoint, route.method, route.path, token); count != route.count {
					t.Errorf("%s %s: %d requests, want %d", route.method, route.path, count, route.count)
				}
			}
		})
	}
}

func checkWorkspaceCreated(t *testing.T, got binaryResult, description string) {
	t.Helper()
	var workspace foundry.Workspace
	if got.code != 0 || json.Unmarshal([]byte(got.stdout), &workspace) != nil {
		t.Fatalf("create: exit=%d stdout=%s stderr=%s", got.code, got.stdout, got.stderr)
	}
	if workspace.ID == "" || workspace.Name != "demo" || workspace.State != "READY" || workspace.DestinationName != "local-k8s" || workspace.Description != description {
		t.Fatalf("unexpected workspace: %+v", workspace)
	}
	if workspace.Profile == nil || workspace.Profile.ID != workspaceProfileID || workspace.Profile.Version != 2 {
		t.Fatalf("unexpected profile: %+v", workspace.Profile)
	}
}

func TestWorkspaceCreateFailures(t *testing.T) {
	endpoint, binary := wiremock(t), buildBinary(t)
	for _, tc := range []struct {
		name, code, category, message, kind string
		status, exit                        int
	}{
		{"duplicate name", "CONFLICT", "CONFLICT", "Workspace name is already in use", "conflict", 400, 4},
		{"profile not found", "NOT_FOUND", "AUTHORIZATION", "Workspace not found", "notFound", 404, 3},
		{"destination not allowed", "INVALID_REQUEST", "VALIDATION", "Destination is not allowed by the Workspace Profile", "usage", 400, 2},
		{"forbidden", "FORBIDDEN", "AUTHORIZATION", "Forbidden", "authentication", 403, 5},
		{"unavailable", "UNAVAILABLE", "UNAVAILABLE", "Workspace persistence is unavailable", "unexpected", 503, 1},
		{"rate limited", "RATE_LIMITED", "RATE_LIMITED", "Rate limited", "unexpected", 429, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			token := uniqueToken(t)
			body, err := json.Marshal(map[string]any{"code": tc.code, "category": tc.category, "message": tc.message, "correlationId": "workspace-trace", "retryable": true})
			if err != nil {
				t.Fatal(err)
			}
			wiremockOverride(t, endpoint, http.MethodPost, foundryurl.Paths().Workspaces().EscapedPath(), token, wiremockResponse{Status: tc.status, Body: string(body)})
			got := runBinary(t, binary, tokenEnv(t, endpoint, token), append(workspaceCreateArgs(), "--json", "--retry", "2"))
			checkErrorEnvelope(t, got, tc.exit, tc.kind, tc.code, "HTTP "+strconv.Itoa(tc.status)+": "+tc.message, "workspace-trace")
			if count := wiremockRequestCount(t, endpoint, http.MethodPost, foundryurl.Paths().Workspaces().EscapedPath(), token); count != 1 {
				t.Fatalf("creation attempted %d times; want 1", count)
			}
		})
	}
}
