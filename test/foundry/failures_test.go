//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func checkErrorEnvelope(t *testing.T, got binaryResult, exit int, kind, code, message, trace string) {
	t.Helper()
	if got.code != exit || got.stdout != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q; want exit %d", got.code, got.stdout, got.stderr, exit)
	}
	var envelope struct {
		Error struct {
			Kind, Code, Message, TraceID string
			Status                       int
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(got.stderr), &envelope); err != nil {
		t.Fatalf("invalid JSON error %q: %v", got.stderr, err)
	}
	if envelope.Error.Kind != kind || envelope.Error.Code != code || envelope.Error.Message != message || envelope.Error.TraceID != trace {
		t.Fatalf("error %+v; want kind=%q code=%q message=%q traceID=%q", envelope.Error, kind, code, message, trace)
	}
}

// Response bodies follow Foundry: v1 problems from ProblemHandler.v1 carry
// message, category, retryable, and correlationId; authentication failures from
// FoundryAuthenticationFilter carry only the RFC 9457 fields, code, and an
// optional traceId.
func TestFailureResponses(t *testing.T) {
	endpoint := wiremock(t)
	binary := buildBinary(t)
	id := testutil.DeploymentID
	v1 := func(status int, code, category, message string, retryable bool) string {
		return fmt.Sprintf(`{"type":%q,"title":%q,"status":%d,"detail":%q,"code":%q,"category":%q,"message":%q,"retryable":%t,"correlationId":"wiremock-trace"}`,
			foundryurl.Problem(strings.ToLower(strings.ReplaceAll(code, "_", "-"))).String(), http.StatusText(status), status, message, code, category, message, retryable)
	}
	cases := []struct {
		name, method, path, body, kind, code, message, trace string
		args                                                 []string
		status, exit, attempts                               int
	}{
		{"missing deployment", "GET", foundryurl.Paths().Deployment(id).EscapedPath(), v1(404, "NOT_FOUND", "AUTHORIZATION", "Not found", false), "notFound", "NOT_FOUND", "HTTP 404: Not found", "wiremock-trace", []string{"get", "--identifier", id}, 404, 3, 1},
		{"invalid request", "POST", foundryurl.Paths().StartDeployment(id).EscapedPath(), v1(400, "INVALID_REQUEST", "VALIDATION", "Invalid request", false), "usage", "INVALID_REQUEST", "HTTP 400: Invalid request", "wiremock-trace", []string{"start", "--identifier", id}, 400, 2, 1},
		{"conflict", "POST", foundryurl.Paths().StartDeployment(id).EscapedPath(), v1(400, "JOB_IN_PROGRESS", "CONFLICT", "Job in progress", false), "conflict", "JOB_IN_PROGRESS", "HTTP 400: Job in progress", "wiremock-trace", []string{"start", "--identifier", id}, 400, 4, 1},
		{"unsupported operation", "POST", foundryurl.Paths().StartDeployment(id).EscapedPath(), v1(400, "UNSUPPORTED", "CAPABILITY", "Destination cannot start", false), "unsupported", "UNSUPPORTED", "HTTP 400: Destination cannot start", "wiremock-trace", []string{"start", "--identifier", id}, 400, 6, 1},
		{"unauthorized", "GET", foundryurl.Paths().Deployments().EscapedPath(), fmt.Sprintf(`{"type":%q,"title":"Unauthorized","status":401,"detail":"Token expired","instance":%q,"code":"UNAUTHORIZED","traceId":"wiremock-trace"}`, foundryurl.Problem("unauthorized").String(), foundryurl.Paths().Deployments().EscapedPath()), "authentication", "UNAUTHORIZED", "HTTP 401: Token expired", "wiremock-trace", []string{"list"}, 401, 5, 1},
		{"forbidden without trace", "GET", foundryurl.Paths().Deployments().EscapedPath(), fmt.Sprintf(`{"type":%q,"title":"Forbidden","status":403,"instance":%q,"code":"FORBIDDEN"}`, foundryurl.Problem("forbidden").String(), foundryurl.Paths().Deployments().EscapedPath()), "authentication", "FORBIDDEN", "HTTP 403: Forbidden", "", []string{"list"}, 403, 5, 1},
		{"retryable read", "GET", foundryurl.Paths().Deployments().EscapedPath(), v1(500, "UNAVAILABLE", "UNAVAILABLE", "Temporarily unavailable", true), "unexpected", "UNAVAILABLE", "HTTP 500: Temporarily unavailable", "wiremock-trace", []string{"list"}, 500, 1, 2},
		{"mutation is not retried", "POST", foundryurl.Paths().StartDeployment(id).EscapedPath(), v1(500, "UNAVAILABLE", "UNAVAILABLE", "Temporarily unavailable", true), "unexpected", "UNAVAILABLE", "HTTP 500: Temporarily unavailable", "wiremock-trace", []string{"start", "--identifier", id}, 500, 1, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			token := uniqueToken(t)
			contentType := "application/json"
			if tc.status == 401 || tc.status == 403 {
				contentType = "application/problem+json"
			}
			wiremockOverride(t, endpoint, tc.method, tc.path, token, wiremockResponse{
				Status: tc.status, Headers: map[string]string{"Content-Type": contentType}, Body: tc.body,
			})
			args := append([]string{"--json", "--retry", "1"}, tc.args...)
			got := runBinary(t, binary, tokenEnv(t, endpoint, token), args)
			checkErrorEnvelope(t, got, tc.exit, tc.kind, tc.code, tc.message, tc.trace)
			switch tc.status {
			case http.StatusUnauthorized:
				requireCLIText(t, got.stderr, "Foundry rejected FOUNDRY_TOKEN", "unset it", "conductor deployments login --help")
			case http.StatusForbidden:
				requireCLIText(t, got.stderr, "conductor deployments identity show", "workspace grants")
			}
			if count := wiremockRequestCount(t, endpoint, tc.method, tc.path, token); count != tc.attempts {
				t.Fatalf("%s %s: %d requests, want %d", tc.method, tc.path, count, tc.attempts)
			}
		})
	}
	t.Run("malformed success response", func(t *testing.T) {
		path := foundryurl.Paths().Deployments().EscapedPath()
		token := uniqueToken(t)
		wiremockOverride(t, endpoint, http.MethodGet, path, token, wiremockResponse{Status: 200, Body: "{invalid"})
		got := runBinary(t, binary, tokenEnv(t, endpoint, token), []string{"--json", "list"})
		checkErrorEnvelope(t, got, 1, "unexpected", "", "invalid Foundry response", "")
		if count := wiremockRequestCount(t, endpoint, http.MethodGet, path, token); count != 1 {
			t.Fatalf("%d requests for malformed response, want 1", count)
		}
	})
	t.Run("request timeout", func(t *testing.T) {
		path := foundryurl.Paths().Deployments().EscapedPath()
		token := uniqueToken(t)
		wiremockOverride(t, endpoint, http.MethodGet, path, token, wiremockResponse{
			Status: 200, FixedDelayMilliseconds: 250, Body: `{"items":[]}`,
		})
		got := runBinary(t, binary, tokenEnv(t, endpoint, token), []string{
			"--json", "--retry", "0", "--request-timeout", "50ms", "list",
		})
		checkErrorEnvelope(t, got, 7, "timeout", "", "HTTP request timed out", "")
		requireCLIText(t, got.stderr, "FOUNDRY_URL", "network connection", "conductor deployments login --help")
		if count := wiremockRequestCount(t, endpoint, http.MethodGet, path, token); count != 1 {
			t.Fatalf("%d requests for timeout, want 1", count)
		}
	})
	t.Run("signed upload idle timeout", func(t *testing.T) {
		token := uniqueToken(t)
		path := testurl.Paths().UploadTicket(token).EscapedPath()
		wiremockOverride(t, endpoint, http.MethodPost, foundryurl.Paths().GenerateUploadURL().EscapedPath(), token, wiremockResponse{
			Status: 200, Headers: map[string]string{"Content-Type": "application/json"},
			Body: fmt.Sprintf(`{"uploadId":"signed-upload-token","uploadUrl":%q,"headers":{"Content-Type":"application/zip"},"method":"PUT","expiresAt":"2099-01-01T00:00:00Z"}`, testutil.AppendPath(t, endpoint, path)),
		})
		wiremockOverride(t, endpoint, http.MethodPut, path, "", wiremockResponse{
			Status: 200, FixedDelayMilliseconds: 250,
		})
		archive := filepath.Join(testutil.Root(), "fixtures/archive/app.zip")
		env := append(tokenEnv(t, endpoint, token), "FOUNDRY_WORKSPACE_ID=workspace")
		got := runBinary(t, binary, env, []string{
			"--json", "--retry", "0", "--upload-idle-timeout", "50ms", "artifact", "upload", "--archive", archive,
		})
		checkErrorEnvelope(t, got, 7, "timeout", "", "signed upload timed out due to inactivity", "")
		if count := wiremockRequestCount(t, endpoint, http.MethodPut, path, ""); count != 1 {
			t.Fatalf("%d upload requests, want 1", count)
		}
	})
}

func tokenEnv(t *testing.T, endpoint, token string) []string {
	t.Helper()
	return append(binaryEnv(t, endpoint), "FOUNDRY_TOKEN="+token)
}
