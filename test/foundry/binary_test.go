package integration

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func command(t *testing.T, name string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = filepath.Join(testutil.Root(), "../..")
	// Keep stderr out of the result: `docker run -d` writes image pull
	// progress there, which would corrupt the returned container ID.
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v\n%s%s", name, err, out, stderr.String())
	}
	return strings.TrimSpace(string(out))
}

func buildBinary(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "foundry")
	command(t, "go", "build", "-o", binary, ".")
	return binary
}

func binaryEnv(t *testing.T, endpoint string) []string {
	t.Helper()
	return []string{
		"HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir(), "PATH=" + os.Getenv("PATH"), "FOUNDRY_CONFIG=" + testutil.Config(t, ""),
		"FOUNDRY_URL=" + endpoint, "NO_COLOR=1", "TERM=xterm", "LANG=C.UTF-8",
	}
}

type binaryResult struct {
	code           int
	stdout, stderr string
}

func runBinary(t *testing.T, binary string, env, args []string) binaryResult {
	t.Helper()
	return runBinaryIn(t, binary, env, args, "", "")
}

func runBinaryIn(t *testing.T, binary string, env, args []string, input, directory string) binaryResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, append([]string{"deployments"}, args...)...)
	cmd.Dir = directory
	cmd.Env = env
	cmd.Stdin = strings.NewReader(input)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("command timed out: %v\n%s", args, stderr.String())
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return binaryResult{cmd.ProcessState.ExitCode(), out.String(), stderr.String()}
}

func TestBinaryDirectoryFromElsewhere(t *testing.T) {
	server := testutil.NewServer(t)
	binary := buildBinary(t)
	project := filepath.Join(testutil.Root(), "fixtures", "archive")
	env := append(binaryEnv(t, server.URL), "FOUNDRY_WORKSPACE_ID=workspace")
	invocationDir := t.TempDir()
	for _, args := range [][]string{
		{"-C", project, "artifact", "upload", "--archive", "app.zip", "--json"},
		{"artifact", "upload", "--directory", invocationDir, "--archive", filepath.Join(project, "app.zip"), "--json"},
	} {
		r := runBinaryIn(t, binary, env, args, "", invocationDir)
		if r.code != 0 || !strings.Contains(r.stdout, "uploadId") {
			t.Fatalf("%v: exit %d, stdout %s, stderr %s", args, r.code, r.stdout, r.stderr)
		}
	}
}

func TestBrokenPipeBinary(t *testing.T) {
	binary := buildBinary(t)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "deployments", "--help")
	cmd.Stdout, cmd.Stderr = w, io.Discard
	if err = cmd.Run(); err != nil {
		t.Fatalf("closed pipe: %v", err)
	}
}
