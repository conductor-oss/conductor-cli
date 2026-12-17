//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/google/uuid"
)

type contractCLI struct {
	t        *testing.T
	binary   string
	env      []string
	routes   *requestRecorder
	settings map[string]string
}

func newContractCLI(t *testing.T, name string) *contractCLI {
	t.Helper()
	settings := contractSettings(t, name)
	dir := t.TempDir()
	routes := recordRequests(t, settings["FOUNDRY_INTEG_URL"])
	env := append(binaryEnv(t, routes.url), "HOME="+dir)
	for _, key := range []string{"FOUNDRY_WORKSPACE_ID", "FOUNDRY_TOKEN", "FOUNDRY_CONDUCTOR_URL", "FOUNDRY_TARGET"} {
		if value := settings[key]; value != "" {
			env = append(env, key+"="+value)
		}
	}
	return &contractCLI{t: t, binary: buildBinary(t), env: env, routes: routes, settings: settings}
}

func (c *contractCLI) run(args ...string) ([]byte, error) {
	return c.runInput(nil, args...)
}

func (c *contractCLI) runInput(input io.Reader, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 22*time.Minute)
	defer cancel()
	// Arguments go directly to the locally built test binary, never through a shell.
	cmd := exec.CommandContext(ctx, c.binary, append([]string{"deployments", "--json"}, args...)...) //nolint:gosec // G702: test-built executable and literal argv, never shell evaluation.
	cmd.Env = c.env
	cmd.Stdin = input
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	before := len(c.routes.snapshot())
	out, err := cmd.Output()
	if err != nil {
		failure := &contractCommandError{cause: fmt.Errorf("%v: %w: %s\nbackend responses: %+v", args, err, stderr.String(), c.routes.snapshot()[before:])}
		_ = json.Unmarshal(stderr.Bytes(), failure)
		return out, failure
	}
	if !json.Valid(out) {
		return out, fmt.Errorf("%v: invalid JSON: %s", args, out)
	}
	return out, nil
}

func (c *contractCLI) mustRun(result any, args ...string) {
	c.t.Helper()
	out, err := c.run(args...)
	if err != nil {
		c.t.Fatal(err)
	}
	if result != nil {
		if err := json.Unmarshal(out, result); err != nil {
			c.t.Fatal(err)
		}
	}
}

func (c *contractCLI) checkAuthenticationRequired() {
	c.t.Helper()
	anonymous := *c
	anonymous.env = slices.DeleteFunc(slices.Clone(c.env), func(entry string) bool {
		return strings.HasPrefix(entry, "FOUNDRY_TOKEN=") || strings.HasPrefix(entry, "FOUNDRY_CONDUCTOR_URL=")
	})
	_, err := anonymous.run("list")
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 5 {
		c.t.Fatalf("backend endpoint must reject unauthenticated requests with exit 5: %v", err)
	}
}

func (c *contractCLI) login() {
	c.t.Helper()
	c.mustRun(nil, "login")
	// Exercise the saved session in subsequent commands without inheriting the
	// user's sessions or retaining the original credential in the environment.
	c.env = slices.DeleteFunc(c.env, func(entry string) bool { return strings.HasPrefix(entry, "FOUNDRY_TOKEN=") })
	c.mustRun(nil, "identity", "show")
}

func (c *contractCLI) assertState(id, state string) {
	c.t.Helper()
	var status core.Status
	before := len(c.routes.snapshot())
	c.mustRun(&status, "status", "--identifier", id)
	c.routes.assertNoRunReads(c.t, before)
	// Background observation can start after the mutation's successful receipt.
	// The newest run need not be terminal; mutation success is checked separately.
	if status.Sandbox.State != state || status.LatestRun == nil {
		c.t.Fatalf("expected %s and a latest run summary: %+v", state, status)
	}
}

func (c *contractCLI) checkReads(created core.Created, name string) {
	c.t.Helper()
	allDestinations := *c
	allDestinations.env = slices.DeleteFunc(slices.Clone(c.env), func(entry string) bool {
		return strings.HasPrefix(entry, "FOUNDRY_TARGET=")
	})
	for _, reader := range []*contractCLI{c, &allDestinations} {
		reader.checkSandboxReads(created, name)
	}
}

func (c *contractCLI) checkSandboxReads(created core.Created, name string) {
	c.t.Helper()
	var detail core.Detail
	c.mustRun(&detail, "get", "--name", name)
	if detail.Sandbox.ID != created.ID || detail.Sandbox.Artifact != created.Image.ArtifactID {
		c.t.Fatalf("unexpected deployment: %+v", detail)
	}
	for _, args := range [][]string{{"list"}, {"list", "--name", name}} {
		var items []core.Sandbox
		before := len(c.routes.snapshot())
		c.mustRun(&items, args...)
		c.routes.assertNoRunReads(c.t, before)
		if !slices.ContainsFunc(items, func(item core.Sandbox) bool { return item.ID == created.ID }) {
			c.t.Fatalf("%v omitted deployment %s", args, created.ID)
		}
	}
}

func (c *contractCLI) checkLifecycle(id string) {
	c.t.Helper()
	for _, step := range []struct {
		operation, state string
		extra            []string
	}{
		{"scale", "READY", []string{"--replicas", "2"}},
		{"stop", "STOPPED", nil},
		{"start", "READY", nil},
	} {
		var accepted core.Accepted
		args := append([]string{step.operation, "--identifier", id, "--wait"}, step.extra...)
		c.mustRunMutation(&accepted, args...)
		if accepted.Run == nil || accepted.Run.State != "SUCCEEDED" {
			c.t.Fatalf("%s: %+v", step.operation, accepted)
		}
		c.assertState(id, step.state)
		replicas := 2
		if step.state == "STOPPED" {
			replicas = 0
		}
		c.checkResources(id, replicas)
	}
}

func isNotFound(err error) bool {
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr) && exitErr.ExitCode() == 3
}

func (c *contractCLI) create(name, archive string) core.Created {
	c.t.Helper()
	args := []string{"create", "--name", name, "--archive", archive, "--wait"}
	if mode := os.Getenv("FOUNDRY_INTEG_WORKER_AUTH"); mode != "" {
		if err := core.ValidateWorkerAuth(mode); err != nil {
			c.t.Fatal(err)
		}
		args = append(args, "--worker-auth", mode)
		if strings.EqualFold(mode, "managed") {
			args = append(args, "--task-def-names", "conductor_foundry_integration")
		}
	}
	var created core.Created
	c.mustRun(&created, args...)
	return created
}

// Real mode uses an existing, operator-provisioned workspace and creates only
// uniquely named test deployments. Session files live in a temporary directory.
func testFoundryContract(t *testing.T) {
	t.Helper()
	name := "cli-" + uuid.NewString()
	c := newContractCLI(t, name)
	c.checkAuthenticationRequired()
	c.login()
	archive := c.settings["FOUNDRY_INTEG_ARCHIVE"]
	if archive == "" {
		archive = filepath.Join(testutil.Root(), "fixtures/archive/app.zip")
	}
	var upload core.UploadedArtifact
	c.mustRun(&upload, "artifact", "upload", "--archive", archive)
	if upload.UploadID == "" || upload.SizeBytes == 0 || len(upload.SHA256) != 64 {
		t.Fatalf("incomplete upload receipt: %+v", upload)
	}
	id := name
	deleted := false
	t.Cleanup(func() {
		if deleted {
			return
		}
		if _, err := c.runMutation("delete", "--identifier", id, "--yes", "--wait"); err != nil && !isNotFound(err) {
			t.Errorf("cleanup deployment %s: %v", id, err)
		}
	})
	created := c.create(name, archive)
	if created.ID == "" {
		t.Fatal("create returned no deployment ID")
	}
	id = created.ID
	if created.Run == nil || created.Run.State != "SUCCEEDED" || !strings.HasPrefix(created.Image.Digest, "sha256:") {
		t.Fatalf("deployment did not complete with a built image: %+v", created)
	}
	t.Logf("created %s (%s), image %s", name, id, created.Image.ImageRef)
	c.assertState(id, "READY")
	c.checkResources(id, 1)
	c.checkReads(created, name)
	c.checkDeploymentConfiguration(created, 0)
	c.checkDeploymentNames(created)
	c.checkTaskDefNamesAdmission(created, name)
	c.checkVersions(created, 1)
	c.checkRemainingCommands(created, name, archive)
	c.checkRuntime(id)
	c.checkLifecycle(id)
	c.checkDeploymentConfiguration(created, 2)
	c.checkVersions(created, 2)
	c.checkUpgradeStub(created)
	c.checkLongHistory()
	c.mustRunMutation(nil, "delete", "--identifier", id, "--yes", "--wait")
	deleted = true
	_, err := c.run("get", "--identifier", id)
	if !isNotFound(err) {
		t.Fatalf("expected not-found exit 3 after delete: %v", err)
	}
	c.checkLogout()
	c.routes.assertCoverage(t, c.settings["FOUNDRY_WORKSPACE_ID"] == "")
}
