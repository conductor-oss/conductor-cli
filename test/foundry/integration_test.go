//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func runCLI(t *testing.T, binary, endpoint string, args []string, input []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, append([]string{"deployments"}, args...)...)
	cmd.Env = append(binaryEnv(t, endpoint), "FOUNDRY_WORKSPACE_ID=workspace")
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, stderr.String())
	}
	if !json.Valid(out) {
		t.Fatalf("invalid JSON: %s", out)
	}
}
func TestFoundryBinary(t *testing.T) {
	modes := []string{"", "none", "managed"}
	if os.Getenv("FOUNDRY_INTEG_URL") != "" {
		modes = []string{os.Getenv("FOUNDRY_INTEG_WORKER_AUTH")}
	}
	for _, mode := range modes {
		name := mode
		if name == "" {
			name = "default"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("FOUNDRY_INTEG_WORKER_AUTH", mode)
			testFoundryContract(t)
		})
	}
}

// Additional input modes use the static fixture; the full behavioral contract
// above runs unchanged against both backends.
func TestInputModes(t *testing.T) {
	endpoint := wiremock(t)
	fixture := &contractCLI{t: t, routes: &requestRecorder{url: endpoint}, settings: map[string]string{"FOUNDRY_TOKEN": "fixture"}}
	fixture.checkResourceAPI(testutil.DeploymentID, "demo", 1)
	binary := filepath.Join(t.TempDir(), "foundry")
	command(t, "go", "build", "-o", binary, ".")
	archive := filepath.Join(testutil.Root(), "fixtures/archive/app.zip")
	for _, args := range commandCases(archive) {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			runCLI(t, binary, endpoint, append([]string{"--json"}, args...), nil)
		})
	}
	for _, operation := range []string{"start", "stop", "scale", "delete"} {
		args := []string{operation, "--name", "demo", "--json"}
		if operation == "scale" {
			args = append(args, "--replicas", "2")
		}
		if operation == "delete" {
			args = append(args, "--yes")
		}
		runCLI(t, binary, endpoint, args, nil)
		runCLI(t, binary, endpoint, append(args, "--wait"), nil)
		args[2] = "-"
		runCLI(t, binary, endpoint, append(args, "--wait"), []byte("demo\ndemo\n"))
	}
	data, err := os.ReadFile(filepath.Join(testutil.Root(), "fixtures/archive/app.zip"))
	if err != nil {
		t.Fatal(err)
	}
	runCLI(t, binary, endpoint, []string{"create", "--task-def-names", "conductor_foundry_integration", "--name", "piped-demo", "--target", "default", "--archive", "-", "--json", "--wait"}, data)
	runCLI(t, binary, endpoint, []string{"artifact", "upload", "--archive", "-", "--json"}, data)
	runCLI(t, binary, endpoint, []string{"get", "--name", "-", "--json"}, []byte("demo\ndemo\n"))
}
func commandCases(archive string) [][]string {
	return [][]string{
		{"create", "--task-def-names", "conductor_foundry_integration", "--name", "new-demo", "--archive", archive, "--target", "default", "--wait"},
		{"get", "--name", "demo"}, {"list"}, {"list", "--name", "demo*"},
		{"status", "--name", "demo"},
		{"list-versions", "--name", "demo"},
		{"get", "--name", "demo", "--version", "2"},
		{"artifact", "upload", "--archive", archive},
	}
}

func TestUnsupportedOperations(t *testing.T) {
	endpoint := wiremock(t)
	binary := buildBinary(t)
	cases := [][]string{
		{"update", "--archive", "missing.zip"},
		{"rollback", "--version", "1"}, {"list-tags"}, {"list-snapshots"},
	}
	for _, args := range cases {
		cmdArgs := append(args, "--identifier", testutil.DeploymentID, "--json")
		r := runBinary(t, binary, binaryEnv(t, endpoint), cmdArgs)
		if r.code != 6 {
			t.Fatalf("%v: exit %d: %s", args, r.code, r.stderr)
		}
	}
}
