//go:build integration

package integration

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestLoginGuidance(t *testing.T) {
	server := wiremock(t)
	settings := newWiremockFixture(t, server, "login-guidance")
	endpoint := settings["FOUNDRY_INTEG_URL"]
	binary := buildBinary(t)
	env := isolatedBinaryEnv(t, endpoint)
	commands := [][]string{{"list"}, {"status", "--identifier", historyDeploymentID}}
	for _, args := range commands {
		for _, format := range []string{"plain", "json"} {
			t.Run(args[0]+" unauthenticated "+format, func(t *testing.T) {
				invocation := append([]string{}, args...)
				if format == "json" {
					invocation = append(invocation, "--json")
				}
				got := runBinary(t, binary, env, invocation)
				checkLoginGuidance(t, got, format)
			})
		}
	}
	credentials := append([]string{}, env...)
	for _, key := range []string{"FOUNDRY_TOKEN"} {
		credentials = append(credentials, key+"="+settings[key])
	}
	got := runBinary(t, binary, credentials, []string{"login"})
	if got.code != 0 {
		t.Fatalf("login failed: %+v", got)
	}
	// The customer keeps the endpoint but no longer supplies any credentials.
	for _, args := range commands {
		got = runBinary(t, binary, env, args)
		if got.code != 0 {
			t.Fatalf("saved session failed for %v: %+v", args, got)
		}
		requireCLIText(t, got.stdout, "history-fixture")
	}
	t.Run("rejected Foundry credentials", func(t *testing.T) {
		path := testutil.Foundry(t, settings["FOUNDRY_INTEG_URL"]).Deployments().EscapedPath()
		wiremockOverride(t, server, http.MethodGet, path, "", wiremockResponse{Status: 401, Body: `{"detail":"Invalid API key"}`})
		// A new home prevents an existing session from bypassing the login check.
		fresh := isolatedBinaryEnv(t, endpoint)
		for _, key := range []string{"FOUNDRY_TOKEN"} {
			fresh = append(fresh, key+"="+settings[key])
		}
		got := runBinary(t, binary, fresh, []string{"list"})
		if got.code != 5 {
			t.Fatalf("unexpected exit: %+v", got)
		}
		requireCLIText(t, got.stderr, "Invalid API key", "FOUNDRY_TOKEN", "conductor deployments login --help")
		if strings.Contains(got.stderr, settings["FOUNDRY_TOKEN"]) {
			t.Fatalf("misleading or sensitive error: %s", got.stderr)
		}
	})
}

func checkLoginGuidance(t *testing.T, got binaryResult, format string) {
	t.Helper()
	if got.code != 5 || got.stdout != "" {
		t.Fatalf("unexpected unauthenticated response: %+v", got)
	}
	guidance := got.stderr
	if format == "json" {
		var body struct {
			Error struct {
				Hint   string
				Status int
			}
		}
		if err := json.Unmarshal([]byte(got.stderr), &body); err != nil || body.Error.Status != 401 {
			t.Fatalf("invalid authentication error: %s (%v)", got.stderr, err)
		}
		guidance = body.Error.Hint
	}
	requireCLIText(t, guidance, "No authentication credentials", "FOUNDRY_TOKEN", "FOUNDRY_URL", "conductor deployments login --help")
}
