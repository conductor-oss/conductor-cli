package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func TestSSOLoginBrowserAndOutput(t *testing.T) {
	for _, tc := range []struct {
		name         string
		flags        []string
		browserError bool
		wantOpen     bool
		wantSave     bool
	}{
		{name: "default", wantOpen: true, wantSave: true},
		{name: "manual", flags: []string{"--no-browser"}, wantSave: true},
		{name: "failed launcher", browserError: true, wantOpen: true, wantSave: true},
		{name: "json", flags: []string{"--json"}, wantOpen: true, wantSave: true},
		{name: "export", flags: []string{"--print-env"}, wantOpen: true},
		{name: "manual export", flags: []string{"--no-browser", "--print-env"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := strings.Repeat("s", 43)
			token := loginToken(time.Now().Add(time.Hour))
			var status atomic.Int32
			status.Store(http.StatusOK)
			var server *httptest.Server
			server = httptest.NewServer(humanSessionHandler(t, &server, id, token, &status))
			defer server.Close()
			env := loginEnv(t, server.URL)
			delete(env, "FOUNDRY_KEY_ID")

			env["FOUNDRY_TOKEN"] = "ignored-shell-token"
			var out, stderr bytes.Buffer
			opened := false
			a := &app{dirs: loginDirs(env), env: env, streams: Streams{Out: &out, Err: &stderr}, openBrowser: func(_ context.Context, link string) error {
				opened = true
				if link != testutil.Foundry(t, server.URL).LoginApproval(id).String() {
					t.Fatalf("unexpected browser URL: %s", link)
				}
				if tc.browserError {
					return errors.New("launcher details must not be printed")
				}
				return nil
			}}
			args := append([]string{"sso", "login"}, tc.flags...)
			cmd := a.command()
			cmd.SetArgs(args)
			if err := cmd.ExecuteContext(t.Context()); err != nil {
				t.Fatal(err)
			}
			if opened != tc.wantOpen || (len(sessionFiles(t, env)) == 1) != tc.wantSave {
				t.Fatalf("opened=%v, files=%v", opened, sessionFiles(t, env))
			}
			if !strings.Contains(stderr.String(), id[:8]) || !strings.Contains(stderr.String(), "before approving") || strings.Contains(stderr.String(), token) || strings.Contains(stderr.String(), "launcher details") {
				t.Fatalf("invalid approval instructions: %s", stderr.String())
			}
			if tc.browserError && !strings.Contains(stderr.String(), "Could not open the browser") {
				t.Fatal("missing browser fallback")
			}
			checkSSOOutput(t, tc.name, out.String(), token, server.URL)
		})
	}
}

func TestSSOLoginValidationBeforeAuthentication(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("invalid login reached Foundry")
	}))
	defer server.Close()
	env := loginEnv(t, server.URL)
	env["FOUNDRY_KEY_ID"] = "saved-key"
	expectCommand(t, []string{"sso", "login"}, env, 2)
	delete(env, "FOUNDRY_KEY_ID")

	for _, args := range [][]string{
		{"login", "--oauth"}, {"sso", "login", "extra"}, {"sso", "login", "--key-id", "saved-key"},
		{"sso", "login", "--shell", "bash"}, {"sso", "login", "--print-env", "--shell", "invalid"},
		{"sso", "login", "--print-env", "--json"}, {"sso", "login", "--print-env", "--csv"},
		{"sso", "login", "--print-env", "--format", "{{.subject}}"},
	} {
		expectCommand(t, args, env, 2)
	}
}

func TestSSOLoginDoesNotOpenInvalidApprovalURL(t *testing.T) {
	id := strings.Repeat("a", 43)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != foundryurl.Paths().CLILogin().Path {
			t.Error("invalid approval reached token polling")
		}
		approval := testutil.Foundry(t, server.URL).LoginApproval(id)
		query := approval.Query()
		query.Set(testurl.QueryRedirectURI, urlutil.Origin(urlutil.HTTPS, testurl.OtherHost).String())
		_, _ = fmt.Fprintf(w, `{"id":%q,"verificationUrl":%q}`, id, urlutil.WithQuery(approval, query).String())
	}))
	defer server.Close()
	env := loginEnv(t, server.URL)
	delete(env, "FOUNDRY_KEY_ID")

	var out, stderr bytes.Buffer
	a := &app{dirs: loginDirs(env), env: env, streams: Streams{Out: &out, Err: &stderr}, openBrowser: func(context.Context, string) error {
		t.Fatal("opened invalid approval URL")
		return nil
	}}
	args := []string{"sso", "login"}
	cmd := a.command()
	cmd.SetArgs(args)
	if err := cmd.ExecuteContext(t.Context()); err == nil || out.Len() != 0 || stderr.Len() != 0 || len(sessionFiles(t, env)) != 0 {
		t.Fatalf("invalid destination was used: %v", err)
	}
}

func checkSSOOutput(t *testing.T, name, output, token, endpoint string) {
	t.Helper()
	switch name {
	case "export", "manual export":
		if output != shellExport("sh", token) {
			t.Fatalf("shell output polluted: %q", output)
		}
	case "json":
		if !strings.Contains(output, `"subject": "person@example.com"`) || strings.Contains(output, token) {
			t.Fatalf("incorrect JSON identity: %s", output)
		}
	default:
		output = testutil.TableText(t, output)
		if !strings.Contains(output, "person@example.com") || !strings.Contains(output, endpoint) || strings.Contains(output, token) {
			t.Fatalf("success output: %q", output)
		}
	}
}

func TestSSOLoginDoesNotRecheckAccessAfterSaving(t *testing.T) {
	for _, flags := range [][]string{nil, {"--json"}, {"--csv"}, {"--format", "{{.subject}}"}} {
		var requests, status atomic.Int32
		status.Store(http.StatusOK)
		var server *httptest.Server
		handler := humanSessionHandler(t, &server, strings.Repeat("s", 43), loginToken(time.Now().Add(time.Hour)), &status)
		server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == foundryurl.Paths().CurrentUser().EscapedPath() && requests.Add(1) > 1 {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			handler.ServeHTTP(w, r)
		}))
		t.Cleanup(server.Close)
		env := loginEnv(t, server.URL)
		delete(env, "FOUNDRY_KEY_ID")

		expectCommand(t, append([]string{"sso", "login", "--no-browser", "--retry=0"}, flags...), env, 0)
		if requests.Load() != 1 || len(sessionFiles(t, env)) != 1 {
			t.Fatal("access rechecked or session not saved")
		}
	}
}
