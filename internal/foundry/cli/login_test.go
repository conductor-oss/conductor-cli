package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func loginToken(exp time.Time) string {
	return "header." + base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, `{"exp":%d}`, exp.Unix())) + ".signature"
}

func loginEnv(t *testing.T, endpoint string) map[string]string {
	t.Helper()
	home := t.TempDir()
	return map[string]string{
		"HOME":           home,
		"FOUNDRY_CONFIG": testutil.Config(t, ""), "FOUNDRY_URL": endpoint,
		"FOUNDRY_CONDUCTOR_URL": testutil.Foundry(t, endpoint).UnversionedAPI().String(),
	}
}

func loginDirs(env map[string]string) config.Directories {
	return config.Directories{StateHome: env["HOME"]}
}

func runAuthCommand(args []string, env map[string]string) (int, string, string) {
	var out, stderr bytes.Buffer
	code := run(context.Background(), args, Streams{In: strings.NewReader(""), Out: &out, Err: &stderr}, env, loginDirs(env))
	return code, out.String(), stderr.String()
}

// expectCommand runs the CLI and fails unless it exits with the given status.
func expectCommand(t *testing.T, args []string, env map[string]string, want int) (string, string) {
	t.Helper()
	code, out, stderr := runAuthCommand(args, env)
	if code != want {
		t.Fatalf("args=%v exit=%d want=%d out=%s error=%s", args, code, want, out, stderr)
	}
	return out, stderr
}

func sessionsDir(t *testing.T, env map[string]string) string {
	t.Helper()
	dir, err := loginDirs(env).StateDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "sessions")
}

func sessionFiles(t *testing.T, env map[string]string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(sessionsDir(t, env), "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestSingleCredentialLoginAndReuse(t *testing.T) {
	for _, name := range []string{"environment", "flag", "flag overrides environment"} {
		t.Run(name, func(t *testing.T) {
			testCredentialLoginAndReuse(t, name)
		})
	}
}

func testCredentialLoginAndReuse(t *testing.T, name string) {
	t.Helper()
	token := "copied-api-key" //nolint:gosec // Deliberately invalid fixture; no live credential.
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != foundryurl.Paths().CurrentUser().EscapedPath() || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("unexpected API request")
		}
		_, _ = w.Write([]byte(`{"id":"app:key","kind":"API_KEY","tenantId":"0001"}`))
	}))
	defer server.Close()
	env := loginEnv(t, server.URL)
	args := []string{"login", "--json"}
	if name == "environment" {
		env["FOUNDRY_TOKEN"] = token
	} else {
		args = append(args, "--token", token)
		if name == "flag overrides environment" {
			env["FOUNDRY_TOKEN"] = "invalid\nstale-token"
		}
	}
	out, errout := expectCommand(t, args, env, 0)
	if strings.Contains(out+errout, token) || len(sessionFiles(t, env)) != 1 {
		t.Fatal("credential disclosed or not saved")
	}
	delete(env, "FOUNDRY_TOKEN")
	expectCommand(t, []string{"identity", "show", "--json"}, env, 0)
	expectCommand(t, []string{"logout", "--all"}, env, 0)
	if len(sessionFiles(t, env)) != 0 || calls.Load() < 2 {
		t.Fatal("session lifecycle failed")
	}
}

func TestPrintEnvUsesSingleCredentialWithoutSaving(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"app:key","kind":"API_KEY"}`))
	}))
	defer server.Close()
	env := loginEnv(t, server.URL)
	out, _ := expectCommand(t, []string{"login", "--token", "copied-key", "--print-env"}, env, 0)
	if out != "export FOUNDRY_TOKEN='copied-key'\n" || len(sessionFiles(t, env)) != 0 {
		t.Fatal("stateless login failed")
	}
}

func TestInvalidTokenFlagDoesNotFallBack(t *testing.T) {
	for _, tc := range []struct {
		name, token string
		code        int
	}{
		{"empty", "", 2},
		{"blank", "   ", 2},
		{"malformed", "secret\nheader", 5},
		{"expired", loginToken(time.Now().Add(-time.Hour)), 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				_, _ = w.Write([]byte(`{"id":"app:key","kind":"API_KEY"}`))
			}))
			defer server.Close()
			env := loginEnv(t, server.URL)
			env["FOUNDRY_TOKEN"] = "valid-existing-key"
			expectCommand(t, []string{"login"}, env, 0)
			before := calls.Load()
			out, errout := expectCommand(t, []string{"login", "--token", tc.token}, env, tc.code)
			if calls.Load() != before || out != "" || len(sessionFiles(t, env)) != 1 {
				t.Fatal("invalid flag contacted the server, fell back, or changed saved sessions")
			}
			if strings.Contains(errout, "secret") || (tc.name == "expired" && strings.Contains(errout, tc.token)) {
				t.Fatal("invalid credential disclosed")
			}
		})
	}
}

func TestInvalidCredentialNeverContactsServer(t *testing.T) {
	env := loginEnv(t, foundryurl.Example().String())
	env["FOUNDRY_TOKEN"] = "secret\nheader"
	out, errout := expectCommand(t, []string{"login"}, env, 5)
	if out != "" || strings.Contains(errout, env["FOUNDRY_TOKEN"]) || len(sessionFiles(t, env)) != 0 {
		t.Fatal("invalid credential escaped validation")
	}
}

func TestShellExportRoundTrip(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell test")
	}
	// Evaluating an export must preserve metacharacters literally.
	value := "quote' double\" backslash\\ $(touch injected) `touch injected` ; $HOME"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", `eval "$FOUNDRY_TEST_EXPORT"; printf '%s' "$FOUNDRY_TOKEN"`)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "FOUNDRY_TEST_EXPORT=" + shellExport("sh", value)}
	cmd.Dir = t.TempDir()
	out, err := cmd.Output()
	if err != nil || string(out) != value {
		t.Fatalf("shell export changed token: %v", err)
	}
	if _, err = os.Stat(filepath.Join(cmd.Dir, "injected")); !os.IsNotExist(err) {
		t.Fatal("shell export executed token contents")
	}
}
