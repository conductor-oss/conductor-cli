package integration

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestSSOBrowserLauncherKeepsShellOutputClean(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("exercises the Linux desktop URL handler")
	}
	id := strings.Repeat("a", 43)
	token := "header." + base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, `{"exp":%d}`, time.Now().Add(time.Hour).Unix())) + ".signature"
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case foundryurl.Paths().CLILogin().Path:
			_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "verificationUrl": testutil.Foundry(t, server.URL).LoginApproval(id).String()})
		case foundryurl.Paths().CLIToken(id).Path:
			_ = json.NewEncoder(w).Encode(map[string]string{"token": token})
		case foundryurl.Paths().CurrentUser().Path:
			_, _ = fmt.Fprint(w, `{"id":"person@example.com","kind":"USER"}`)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer server.Close()
	binary := buildBinary(t)
	directory := t.TempDir()
	launcher := filepath.Join(directory, "xdg-open")
	const script = `#!/bin/sh
printf '%s' "$1" > "$FOUNDRY_TEST_BROWSER_URL"
echo browser-process-stdout
echo browser-process-stderr >&2
exit 1
`
	if err := os.WriteFile(launcher, []byte(script), 0700); err != nil { //nolint:gosec // G306: private executable browser fixture in t.TempDir.
		t.Fatal(err)
	}
	record := filepath.Join(directory, "url")
	env := append(isolatedBinaryEnv(t, server.URL), "PATH="+directory, "FOUNDRY_TEST_BROWSER_URL="+record)
	got := runBinary(t, binary, env, []string{"sso", "login", "--print-env"})
	if got.code != 0 || got.stdout != "export FOUNDRY_TOKEN='"+token+"'\n" || strings.Contains(got.stderr, "browser-process") || strings.Contains(got.stderr, token) {
		t.Fatalf("browser process polluted output: %+v", got)
	}
	requireCLIText(t, got.stderr, "Could not open the browser", id[:8])
	data, err := os.ReadFile(record)
	if err != nil || string(data) != testutil.Foundry(t, server.URL).LoginApproval(id).String() {
		t.Fatalf("wrong URL passed to the system handler: %q, %v", data, err)
	}
}
