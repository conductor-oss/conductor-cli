package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func TestHumanSessionUsesFoundryIdentityAndPersists(t *testing.T) {
	id := strings.Repeat("a", 43)
	token := loginToken(time.Now().Add(time.Hour))
	var status atomic.Int32
	status.Store(http.StatusOK)
	var server *httptest.Server
	server = httptest.NewServer(humanSessionHandler(t, &server, id, token, &status))
	defer server.Close()
	env := loginEnv(t, server.URL)
	delete(env, "FOUNDRY_KEY_ID")

	out, errout := expectCommand(t, []string{"sso", "login", "--no-browser", "--json"}, env, 0)
	if strings.Contains(out, `"access"`) || !strings.Contains(out, `"subject": "person@example.com"`) || !strings.Contains(errout, id[:8]) || strings.Contains(out+errout, token) {
		t.Fatal("incorrect human identity or token disclosure")
	}
	files := sessionFiles(t, env)
	if len(files) != 1 {
		t.Fatal("human session not saved")
	}
	out, _ = expectCommand(t, []string{"identity", "show", "--json"}, env, 0)
	if !strings.Contains(out, `"source": "session"`) || !strings.Contains(out, `"canManageApiKeys": true`) {
		t.Fatal("human session/access not reused")
	}
	checkHumanExpiry(t, env, files[0], token)
	status.Store(http.StatusUnauthorized)
	_, errout = expectCommand(t, []string{"identity", "show"}, env, 5)
	if !strings.Contains(errout, "sso login") || len(sessionFiles(t, env)) != 0 {
		t.Fatal("revoked human session not invalidated")
	}
}

func TestAPIKeyLoginReportsMissingFoundryAssignment(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case foundryurl.Paths().CurrentUser().EscapedPath():
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":"FORBIDDEN","detail":"A Foundry tenant assignment is required"}`))
		default:
			t.Error("unexpected endpoint")
		}
	}))
	defer server.Close()
	env := loginEnv(t, server.URL)
	env["FOUNDRY_TOKEN"] = "single-key"
	env["FOUNDRY_CONDUCTOR_URL"] = urlutil.Origin(urlutil.HTTP, testurl.UnreachableHost).String()
	out, errout := expectCommand(t, []string{"login", "--json"}, env, 5)
	if out != "" || !strings.Contains(errout, "tenant assignment") {
		t.Fatal("login ignored missing Foundry assignment")
	}
	expectCommand(t, []string{"login", "--conductor-url", urlutil.Origin(urlutil.HTTP, testurl.UnreachableHost).String()}, env, 2)
}

func humanSessionHandler(t *testing.T, server **httptest.Server, id, token string, status *atomic.Int32) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case foundryurl.Paths().CLILogin().EscapedPath():
			_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "verificationUrl": testutil.Foundry(t, (*server).URL).LoginApproval(id).String()})
		case foundryurl.Paths().CLIToken(id).EscapedPath():
			_ = json.NewEncoder(w).Encode(map[string]string{"token": token})
		case foundryurl.Paths().CurrentUser().EscapedPath():
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("missing bearer token")
			}
			w.WriteHeader(int(status.Load()))
			if status.Load() == http.StatusOK {
				_, _ = w.Write([]byte(`{"id":"person@example.com","kind":"USER","tenantId":"0002","tenantAdmin":true,"canManageApiKeys":true}`))
			}
		default:
			t.Error("unexpected endpoint")
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func checkHumanExpiry(t *testing.T, env map[string]string, file, token string) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	expired := strings.Replace(string(data), token, loginToken(time.Now().Add(-time.Hour)), 1)
	if err = os.WriteFile(file, []byte(expired), 0600); err != nil { //nolint:gosec // G703: test-owned session under an isolated t.TempDir.
		t.Fatal(err)
	}
	_, errout := expectCommand(t, []string{"identity", "show"}, env, 5)
	if !strings.Contains(errout, "sso login") {
		t.Fatal("missing human expiry recovery")
	}
	if err = os.WriteFile(file, data, 0600); err != nil { //nolint:gosec // G703: test-owned session under an isolated t.TempDir.
		t.Fatal(err)
	}
}

func TestWorkspaceAccessResponses(t *testing.T) {
	for _, tc := range []struct {
		name         string
		args         []string
		denied       string
		status, exit int
	}{
		{"viewer reads", []string{"list", "--json"}, "", 0, 0},
		{"viewer cannot write", []string{"start", "--identifier", testutil.DeploymentID, "--wait=false", "--json"}, "POST", http.StatusForbidden, 5},
		{"editor writes", []string{"start", "--identifier", testutil.DeploymentID, "--wait=false", "--json"}, "", 0, 0},
		{"revoked grant hides resource", []string{"get", "--identifier", testutil.DeploymentID, "--json"}, "GET", http.StatusNotFound, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := testutil.NewServer(t)
			endpoint, err := url.Parse(backend.URL)
			if err != nil {
				t.Fatal(err)
			}
			proxy := httputil.NewSingleHostReverseProxy(endpoint)
			var denials atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer fixture-token" || r.Header.Get("X-Authorization") != "" {
					t.Error("incorrect authentication")
				}
				if r.Method == tc.denied {
					denials.Add(1)
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(`{"detail":"Workspace access denied"}`))
					return
				}
				proxy.ServeHTTP(w, r)
			}))
			defer server.Close()
			env := loginEnv(t, server.URL)
			env["FOUNDRY_TOKEN"] = "fixture-token"
			_, stderr := expectCommand(t, tc.args, env, tc.exit)
			if tc.exit != 0 && denials.Load() != 1 {
				t.Fatal("denied request was replayed")
			}
			if tc.status == http.StatusForbidden && !strings.Contains(stderr, "EDITOR") {
				t.Fatal("missing workspace grant guidance")
			}
		})
	}
}
