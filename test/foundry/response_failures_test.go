//go:build integration

package integration

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/google/uuid"
)

func TestUploadRecoversFromBrokenWorkspaceResponse(t *testing.T) {
	endpoint, binary := wiremock(t), buildBinary(t)
	token := uniqueToken(t)
	scenario := uuid.NewString()
	request := wiremockRequest(http.MethodGet, foundryurl.Paths().Workspaces().EscapedPath(), token)
	wiremockStub(t, endpoint, map[string]any{
		"priority": 1, "request": request,
		"scenarioName": scenario, "requiredScenarioState": "Started", "newScenarioState": "recovered",
		"response": map[string]any{"fault": "MALFORMED_RESPONSE_CHUNK"},
	})
	args := []string{"--json", "artifact", "upload", "--target", "default", "--archive", filepath.Join(testutil.Root(), "fixtures/archive/app.zip")}
	got := runBinary(t, binary, tokenEnv(t, endpoint, token), args)
	var receipt core.UploadedArtifact
	if got.code != 0 || json.Unmarshal([]byte(got.stdout), &receipt) != nil || receipt.UploadID != "signed-upload-token" {
		t.Fatalf("upload: exit=%d stdout=%s stderr=%s", got.code, got.stdout, got.stderr)
	}
	if count := wiremockRequestCount(t, endpoint, http.MethodGet, foundryurl.Paths().Workspaces().EscapedPath(), token); count != 2 {
		t.Fatalf("workspace reads=%d, want 2", count)
	}
	if count := wiremockRequestCount(t, endpoint, http.MethodPost, foundryurl.Paths().GenerateUploadURL().EscapedPath(), token); count != 1 {
		t.Fatalf("upload tickets=%d, want 1", count)
	}
}
