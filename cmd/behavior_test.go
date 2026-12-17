package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Reuse the test executable so CLI subprocesses inherit race instrumentation.
// Each process gets fresh Cobra/Viper globals and an isolated configuration home.
func TestCLIProcess(t *testing.T) {
	if os.Getenv("CONDUCTOR_TEST_PROCESS") != "1" {
		return
	}
	separator := slices.Index(os.Args, "--")
	if separator < 0 {
		t.Fatal("missing CLI argument separator")
	}
	os.Args = append([]string{"conductor"}, os.Args[separator+1:]...)
	if os.Getenv("CONDUCTOR_TEST_OFFLINE") == "1" {
		http.DefaultTransport = offlineTransport{}
		Version = "v0.0.1"
	}
	Execute(context.Background())
	if os.Getenv("CONDUCTOR_TEST_CHECK_MAN_COMMAND") == "1" {
		count := 0
		for _, command := range rootCmd.Commands() {
			if command.Name() == "man" {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("expected one man command after Execute, got %d", count)
		}
	}
	os.Exit(0)
}

func cliCommand(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	command := exec.CommandContext(ctx, binary, append([]string{"-test.run=^TestCLIProcess$", "--"}, args...)...)
	home := t.TempDir()
	command.Dir = home
	command.Env = []string{
		"CONDUCTOR_TEST_PROCESS=1", "HOME=" + home, "USERPROFILE=" + home,
		"PATH=" + os.Getenv("PATH"), "NO_COLOR=1", "TERM=xterm", "LANG=C.UTF-8",
		"SYSTEMROOT=" + os.Getenv("SYSTEMROOT"),
	}
	// Keep subprocess coverage in the parent test's profile and avoid runtime
	// warnings on stderr from instrumented binaries without GOCOVERDIR.
	if coverDir := os.Getenv("GOCOVERDIR"); coverDir != "" {
		command.Env = append(command.Env, "GOCOVERDIR="+coverDir)
	}
	command.WaitDelay = time.Second
	return command
}

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	command := cliCommand(t, args...)
	var out, stderr bytes.Buffer
	command.Stdout, command.Stderr = &out, &stderr
	err := command.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return command.ProcessState.ExitCode(), out.String(), stderr.String()
}

func TestCLIVersionIncludesBuildMetadata(t *testing.T) {
	t.Parallel()
	code, out, stderr := runCLI(t, "--version")
	want := fmt.Sprintf("conductor version %s (commit: %s, built: %s)\n", Version, Commit, Date)
	if code != 0 || stderr != "" || out != want {
		t.Fatalf("exit=%d stdout=%q stderr=%q; want stdout=%q", code, out, stderr, want)
	}
}

func TestCLIHelpWithoutConfiguration(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"--help"}, {"workflow", "--help"}, {"worker", "stdio", "--help"}, {"config", "save", "--help"},
		{"auth", "create-api-key", "--help"}, {"integration", "create", "--help"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			code, out, stderr := runCLI(t, args...)
			if code != 0 || stderr != "" || !strings.Contains(out, "USAGE") {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, out, stderr)
			}
			if strings.ContainsAny(out, "\x1b\r") {
				t.Fatalf("redirected help contains terminal controls: %q", out)
			}
		})
	}
}

func TestCLIAuthFailureWithNewProfile(t *testing.T) {
	t.Parallel()
	command := cliCommand(t, "auth", "create-api-key", "--profile", "new-profile", "--name", "!")
	command.Env = append(command.Env, "CONDUCTOR_AUTH_TOKEN=invalid-token")
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || stdout.Len() != 0 {
		t.Fatalf("exit=%v stdout=%q stderr=%q", err, &stdout, &stderr)
	}
	want := "Error: create-api-key failed (invalid_name): invalid --name \"!\": use 1-64 letters, digits, spaces, _ . or -, starting with a letter or digit\n"
	if stderr.String() != want {
		t.Fatalf("stderr=%q; want %q", &stderr, want)
	}
}

func TestCLIJSONOutput(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/metadata/workflow/demo" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"demo","version":1,"tasks":[]}`))
	}))
	t.Cleanup(server.Close)
	code, out, stderr := runCLI(t, "--server", server.URL, "workflow", "get", "demo")
	var workflow struct {
		Name    string `json:"name"`
		Version int    `json:"version"`
	}
	if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &workflow) != nil || workflow.Name != "demo" || workflow.Version != 1 {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, out, stderr)
	}
}

func TestCLIUserAgent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"sdk", []string{"workflow", "get", "demo"}},
		{"sdk-auth", []string{"--auth-key", "key", "--auth-secret", "secret", "workflow", "get", "demo"}},
		{"agent", []string{"agent", "list"}},
		{"agent-auth", []string{"--auth-key", "key", "--auth-secret", "secret", "agent", "list"}},
		{"stream", []string{"agent", "stream", "execution"}},
		{"debug-search", []string{"workflow", "search", "--debug"}},
		{"registry", []string{"--server-type", "Enterprise", "worker", "list-remote"}},
		{"whoami", []string{"--auth-key", "key", "--auth-secret", "secret", "whoami"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var requests atomic.Int32
			want := "conductor-cli/" + Version + " (git:" + strings.TrimSuffix(Commit, " (modified)") + ")"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if got := r.Header.Values("User-Agent"); len(got) != 1 || got[0] != want {
					t.Errorf("%s User-Agent = %q, want %q", r.URL.Path, got, want)
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/token":
					_, _ = w.Write([]byte(`{"token":"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ0ZXN0In0.signature"}`))
				case "/api/metadata/workflow/demo":
					_, _ = w.Write([]byte(`{"name":"demo","version":1,"tasks":[]}`))
				case "/api/workflow/search":
					_, _ = w.Write([]byte(`{"results":[],"totalHits":0}`))
				default:
					if strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
						w.Header().Set("Content-Type", "text/event-stream")
						_, _ = w.Write([]byte("event: done\ndata: {}\n\n"))
					} else {
						_, _ = w.Write([]byte(`[]`))
					}
				}
			}))
			t.Cleanup(server.Close)
			code, out, stderr := runCLI(t, append([]string{"--server", server.URL}, tc.args...)...)
			if code != 0 || requests.Load() == 0 {
				t.Fatalf("exit=%d requests=%d stdout=%q stderr=%q", code, requests.Load(), out, stderr)
			}
		})
	}
}

func TestCLIUsageError(t *testing.T) {
	t.Parallel()
	code, out, stderr := runCLI(t, "--unknown-flag")
	if code != 1 || out != "" || !strings.Contains(stderr, "Unknown flag: --unknown-flag") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, out, stderr)
	}
}

func TestCLIFoundryUserAgent(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if got := r.Header.Values("User-Agent"); len(got) != 1 || got[0] != userAgent() {
			t.Errorf("%s User-Agent = %q, want %q", r.URL.Path, got, userAgent())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	t.Cleanup(server.Close)
	command := cliCommand(t, "deployments", "workspace", "list", "--json")
	command.Env = append(command.Env, "FOUNDRY_URL="+server.URL, "FOUNDRY_TOKEN=test-token")
	out, err := command.CombinedOutput()
	if err != nil || requests.Load() != 1 {
		t.Fatalf("err=%v requests=%d output=%q", err, requests.Load(), out)
	}
}
