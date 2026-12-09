package cmd

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The subprocess fails even when the caller ignores the HTTP error.
type offlineTransport struct{}

func (offlineTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	panic("offline CLI attempted an HTTP request to " + req.URL.Host)
}

func offlineCLI(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	command := cliCommand(t, args...)
	command.Env = append(command.Env, "CONDUCTOR_TEST_OFFLINE=1")
	return command
}

func TestCompletionScripts(t *testing.T) {
	t.Parallel()
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		for _, noDescriptions := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/no-descriptions=%v", shell, noDescriptions), func(t *testing.T) {
				t.Parallel()
				command := offlineCLI(t, "completion", shell, "--no-descriptions="+strconv.FormatBool(noDescriptions))
				var stderr bytes.Buffer
				command.Stderr = &stderr
				out, err := command.Output()
				if err != nil || stderr.Len() != 0 || !bytes.Contains(out, []byte("__complete")) || bytes.Contains(out, []byte("\x1b")) {
					t.Fatalf("script: %v stderr=%s stdout=%s", err, &stderr, out)
				}
				if shell == "bash" || shell == "zsh" {
					if _, err := exec.LookPath(shell); err != nil {
						return
					}
					check := exec.CommandContext(t.Context(), shell, "-n")
					check.Stdin = bytes.NewReader(out)
					if output, err := check.CombinedOutput(); err != nil {
						t.Fatalf("shell syntax: %v: %s", err, output)
					}
				}
			})
		}
	}
}

func TestCompletionProtocol(t *testing.T) {
	t.Parallel()
	cases := []struct {
		args      []string
		want      []string
		directive int
	}{
		{[]string{""}, []string{"workflow", "completion", "man", "agent", "auth"}, 4},
		{[]string{"auth", ""}, []string{"create-api-key"}, 4},
		{[]string{"auth", "create-api-key", ""}, nil, 4},
		{[]string{"auth", "create-api-key", "--name", ""}, nil, 4},
		{[]string{"integration", ""}, []string{"create", "models", "add-model"}, 4},
		{[]string{"integration", "create", "--"}, []string{"--interactive", "--advanced", "--model", "--set"}, 4},
		{[]string{"integration", "create", "--type", ""}, nil, 4},
		{[]string{"integration", "create", "--name", ""}, nil, 4},
		{[]string{"integration", "create", "--model", ""}, nil, 4},
		{[]string{"integration", "create", "--set", ""}, nil, 4},
		{[]string{"integration", "models", ""}, nil, 4},
		{[]string{"integration", "add-model", ""}, nil, 4},
		{[]string{"integration", "add-model", "anthropic", "--model", ""}, nil, 4},
		{[]string{"completion", ""}, []string{"bash", "zsh", "fish", "powershell"}, 4},
		{[]string{"workflow", "get", ""}, nil, 4},
		{[]string{"workflow", "start", "--workflow", ""}, nil, 4},
		{[]string{"workflow", "search", "--status", ""}, []string{"COMPLETED", "RUNNING"}, 4},
		{[]string{"task", "signal", "--status", ""}, []string{"FAILED_WITH_TERMINAL_ERROR"}, 4},
		{[]string{"agent", "init", "--format", ""}, []string{"json", "yaml"}, 4},
		{[]string{"--server-type", ""}, []string{"OSS", "Enterprise"}, 4},
		{[]string{"--auth-token", ""}, nil, 4},
		{[]string{"--profile", ""}, nil, 4},
		{[]string{"--config", ""}, nil, 0},
		{[]string{"workflow", "start", "--file", ""}, nil, 0},
		{[]string{"integration", "create", "--file", ""}, nil, 0},
		{[]string{"workflow", "create", ""}, nil, 0},
		{[]string{"workflow", "create", "workflow.json", ""}, nil, 4},
		{[]string{"agent", "compile", ""}, nil, 0},
		{[]string{"api-gateway", "service", "create", ""}, nil, 0},
		{[]string{"api-gateway", "service", "create", "service.json", ""}, nil, 4},
		{[]string{"api-gateway", "service", "update", ""}, nil, 4},
		{[]string{"api-gateway", "service", "update", "service-id", ""}, nil, 0},
		{[]string{"api-gateway", "service", "update", "service-id", "service.json", ""}, nil, 4},
		{[]string{"api-gateway", "auth", "create", ""}, nil, 0},
		{[]string{"api-gateway", "auth", "create", "auth.json", ""}, nil, 4},
		{[]string{"api-gateway", "auth", "update", ""}, nil, 4},
		{[]string{"api-gateway", "auth", "update", "auth-id", ""}, nil, 0},
		{[]string{"api-gateway", "auth", "update", "auth-id", "auth.json", ""}, nil, 4},
		{[]string{"api-gateway", "route", "create", ""}, nil, 4},
		{[]string{"api-gateway", "route", "create", "service-id", ""}, nil, 0},
		{[]string{"api-gateway", "route", "create", "service-id", "route.json", ""}, nil, 4},
		{[]string{"api-gateway", "route", "update", ""}, nil, 4},
		{[]string{"api-gateway", "route", "update", "service-id", ""}, nil, 4},
		{[]string{"api-gateway", "route", "update", "service-id", "/route", ""}, nil, 0},
		{[]string{"api-gateway", "route", "update", "service-id", "/route", "route.json", ""}, nil, 4},
		{[]string{"worker", "stdio", "--type", "task", ""}, nil, 0},
		{[]string{"worker", "stdio", "python3", "wor"}, nil, 0},
		{[]string{"worker", "stdio", "--type", "task", "--", "python3", "worker.py", ""}, nil, 0},
		{[]string{"man", "--output", ""}, nil, 16},
		{[]string{"worker", "stdio", "--type", ""}, nil, 4},
		{[]string{"agent", "run", "--name", ""}, nil, 4},
		{[]string{"integration", "get", ""}, nil, 4},
	}
	for _, protocol := range []string{"__complete", "__completeNoDesc"} {
		for _, tc := range cases {
			t.Run(protocol+"/"+strings.Join(tc.args, " "), func(t *testing.T) {
				t.Parallel()
				command := offlineCLI(t, append([]string{protocol}, tc.args...)...)
				var stderr bytes.Buffer
				command.Stderr = &stderr
				out, err := command.Output()
				if err != nil || !strings.HasSuffix(string(out), fmt.Sprintf(":%d\n", tc.directive)) {
					t.Fatalf("completion: %v stdout=%s stderr=%s", err, out, &stderr)
				}
				for _, want := range tc.want {
					if !strings.Contains(string(out), want) {
						t.Errorf("missing %q in %s", want, out)
					}
				}
				if tc.want == nil && string(out) != fmt.Sprintf(":%d\n", tc.directive) {
					t.Errorf("unexpected suggestions: %s", out)
				}
			})
		}
	}
}

func TestDocumentationIgnoresConfiguration(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"completion", "bash"}, {"completion", "zsh"}, {"completion", "fish"}, {"completion", "powershell"},
		{"__complete", "workflow", "get", ""}, {"__completeNoDesc", "--server-type", ""},
		{"__complete", "auth", "create-api-key", "--name", ""},
		{"__completeNoDesc", "integration", "create", "--type", ""},
		{"__complete", "integration", "models", ""},
		{"__completeNoDesc", "integration", "add-model", "anthropic", "--model", ""},
		{"man", "--output", filepath.Join(t.TempDir(), "manuals")},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			args = append([]string{"--profile", "missing-profile", "--verbose"}, args...)
			command := offlineCLI(t, args...)
			command.Env = append(command.Env, "CONDUCTOR_AUTH_TOKEN=invalid-token", "CONDUCTOR_SERVER_URL=http://127.0.0.1:1")
			var stderr bytes.Buffer
			command.Stderr = &stderr
			out, err := command.Output()
			if err != nil || strings.Contains(string(out), "Using ") || strings.Contains(stderr.String(), "Error") {
				t.Fatalf("offline command: %v stdout=%s stderr=%s", err, out, &stderr)
			}
			entries, err := os.ReadDir(command.Dir)
			if err != nil || len(entries) != 0 {
				t.Fatalf("command changed config home: %v entries=%v", err, entries)
			}
		})
	}
}
