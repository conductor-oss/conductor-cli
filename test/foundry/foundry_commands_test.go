//go:build integration

package integration

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/auth"
	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

func (c *contractCLI) expectExit(code int, args ...string) {
	c.t.Helper()
	_, err := c.run(args...)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != code {
		c.t.Fatalf("expected exit %d for %v: %v", code, args, err)
	}
	c.t.Logf("command %v: expected exit %d", args, code)
}

func (c *contractCLI) checkVersions(created core.Created, active uint32) {
	c.t.Helper()
	var versions []core.Version
	c.mustRun(&versions, "list-versions", "--identifier", created.ID)
	if len(versions) != int(active) {
		c.t.Fatalf("expected %d revisions, got %+v", active, versions)
	}
	for _, version := range versions {
		if version.Artifact != created.Image.ArtifactID || version.ImageReference != created.Image.ImageRef || version.Active != (version.Version == active) {
			c.t.Fatalf("incorrect revision after scale/start/stop: %+v", version)
		}
		var detail core.Detail
		c.mustRun(&detail, "get", "--identifier", created.ID, "--version", strconv.FormatUint(uint64(version.Version), 10))
		if detail.Version == nil || *detail.Version != version {
			c.t.Fatalf("version detail differs from list: %+v vs %+v", detail.Version, version)
		}
	}
	c.expectExit(3, "get", "--identifier", created.ID, "--version", "4294967295")
	c.t.Logf("revision list and get: %d versions, v%d active", len(versions), active)
}

func (c *contractCLI) checkDeploymentConfiguration(created core.Created, replicas uint32) {
	c.t.Helper()
	d, err := c.directClient().GetDeployment(c.t.Context(), created.ID)
	if err != nil {
		c.t.Fatal(err)
	}
	var detail core.Detail
	c.mustRun(&detail, "get", "--identifier", created.ID)
	if d.WorkspaceID == "" || detail.Sandbox.Workspace != d.WorkspaceID {
		c.t.Fatal("deployment workspace was not preserved in CLI output")
	}
	if expected := c.settings["FOUNDRY_WORKSPACE_ID"]; expected != "" && d.WorkspaceID != expected {
		c.t.Fatal("deployment did not use the selected workspace")
	}
	config := d.DesiredConfiguration
	if config.DestinationName == "" {
		c.t.Fatal("workspace destination default missing")
	}
	c.checkWorkspace(d.WorkspaceID, config.DestinationName)
	c.checkCapacity(config.Capacity, replicas)
	wantKind := "TOOL"
	wantAuth := ""
	var wantNames []string
	if strings.EqualFold(os.Getenv("FOUNDRY_INTEG_WORKER_AUTH"), "managed") {
		wantKind = "WORKER"
		wantAuth = "MANAGED"
		wantNames = []string{"conductor_foundry_integration"}
	}
	if d.Kind != wantKind || detail.Sandbox.Kind != wantKind {
		c.t.Fatalf("deployment kind = %q, CLI kind = %q, want %q", d.Kind, detail.Sandbox.Kind, wantKind)
	}
	if !slices.Equal(config.TaskDefNames, wantNames) {
		c.t.Fatalf("task definition names = %v, want %v", config.TaskDefNames, wantNames)
	}
	if config.WorkerAuthentication != wantAuth {
		c.t.Fatalf("worker authentication = %q, want %q", config.WorkerAuthentication, wantAuth)
	}
	c.t.Logf("deployment %s: kind=%s workerAuthentication=%q taskDefNames=%v", created.ID, d.Kind, config.WorkerAuthentication, config.TaskDefNames)
}

func (c *contractCLI) checkCapacity(capacity *foundry.CapacityPolicy, replicas uint32) {
	c.t.Helper()
	if capacity == nil || capacity.Mode != "PROVISIONED" || capacity.MinInstances == 0 || capacity.MinInstances > capacity.MaxInstances {
		c.t.Fatalf("profile capacity defaults missing: %+v", capacity)
	}
	if replicas != 0 && (capacity.MinInstances != replicas || capacity.MaxInstances != replicas) {
		c.t.Fatalf("capacity after scale/stop/start: %+v", capacity)
	}
}

func (c *contractCLI) checkTaskDefNamesAdmission(created core.Created, name string) {
	c.t.Helper()
	client := c.directClient()
	d, err := client.GetDeployment(c.t.Context(), created.ID)
	if err != nil {
		c.t.Fatal(err)
	}
	_, err = client.CreateDeployment(c.t.Context(), foundry.CreateDeploymentRequest{
		Name: name + "-missing-task-def-names", Kind: "WORKER", ArtifactID: created.Image.ArtifactID,
		WorkspaceID: d.WorkspaceID, Configuration: foundry.DeploymentConfiguration{},
	})
	if err == nil {
		c.t.Cleanup(func() {
			_, _ = c.run("delete", "--name", name+"-missing-task-def-names", "--yes", "--wait")
		})
		c.t.Fatal("worker deployment unexpectedly accepted missing task definition names")
	}
	f := fault.From(err)
	if f.Exit != 2 || f.Status != 400 || f.Code != "INVALID_REQUEST" ||
		!strings.HasSuffix(f.Message, "WORKER deployments require taskDefNames") {
		c.t.Fatalf("task definition admission changed: %v", err)
	}
	items, err := client.FindDeploymentsByName(c.t.Context(), name+"-missing-task-def-names")
	if err != nil || len(items) != 0 {
		c.t.Fatalf("rejected worker deployment persisted a resource: %v", err)
	}
	c.t.Logf("task definition admission: %s", f.Message)
}

func (c *contractCLI) checkRemainingCommands(created core.Created, name, archive string) {
	c.t.Helper()
	c.checkUnsupported(created.ID, name)
	before := len(c.routes.snapshot())
	c.expectExit(4, "deploy", "--task-def-names", "conductor_foundry_integration", "--name", name, "--archive", "does-not-exist.zip")
	c.routes.assertNoWrites(c.t, before)
	var items []core.Sandbox
	c.mustRun(&items, "list", "--name", name+"*", "--status", "ready")
	if len(items) != 1 || items[0].ID != created.ID {
		c.t.Fatalf("glob/status search: %+v", items)
	}
	items = nil
	c.mustRun(&items, "list", "--name", strings.ToUpper(name)+"*", "--ignore-case")
	if len(items) != 1 || items[0].ID != created.ID {
		c.t.Fatalf("case-insensitive name filter: %+v", items)
	}
	c.checkBatchReads(created.ID, name)
	c.checkStdinUpload(archive)
	c.checkIdentityCommands()
	for _, format := range []string{"--csv", ""} {
		args := []string{"list", "--name", name}
		if format != "" {
			args = append(args, format)
		}
		result := runBinary(c.t, c.binary, c.env, args)
		if result.code != 0 || !strings.Contains(result.stdout, name) {
			c.t.Fatalf("%s search: exit %d, stderr %s", format, result.code, result.stderr)
		}
	}
}

func (c *contractCLI) checkUnsupported(id, name string) {
	c.t.Helper()
	cases := [][]string{
		{"update", "--identifier", id, "--archive", "does-not-exist.zip"},
		{"rollback", "--identifier", id, "--version", "1", "--wait"},
		{"take-snapshot", "--identifier", id, "--snapshot-name", "live-check", "--wait"},
		{"resume-snapshot", "--identifier", id, "--snapshot-name", "live-check", "--wait"},
		{"list-snapshots", "--identifier", id},
		{"add-tag", "--identifier", id, "test=live"},
		{"delete-tag", "--identifier", id, "test"},
		{"list-tags", "--identifier", id},
		{"list", "--tag", "test=live"},
		{"deploy", "--task-def-names", "conductor_foundry_integration", "--name", name + "-tags", "--archive", "does-not-exist.zip", "--tag", "test=live"},
	}
	for _, args := range cases {
		before := len(c.routes.snapshot())
		c.expectExit(6, args...)
		c.routes.assertNoWrites(c.t, before)
	}
}

func (c *contractCLI) checkBatchReads(id, name string) {
	c.t.Helper()
	for _, operation := range []string{"get", "status"} {
		before := len(c.routes.snapshot())
		out, err := c.runInput(strings.NewReader(name+"\n"+name+"\n"), operation, "--name", "-")
		if err != nil {
			c.t.Fatal(err)
		}
		c.assertBatchLookup(operation, before)
		var results []struct{ Sandbox core.Sandbox }
		if err = json.Unmarshal(out, &results); err != nil || len(results) != 2 {
			c.t.Fatalf("batch %s: invalid results: %v", operation, err)
		}
		for _, result := range results {
			if result.Sandbox.ID != id {
				c.t.Fatalf("batch %s returned wrong deployment", operation)
			}
		}
	}
	out, err := c.runInput(strings.NewReader(name+"\n"+name+"-missing\n"), "get", "--name", "-")
	var exit *exec.ExitError
	var results []core.Detail
	if !errors.As(err, &exit) || exit.ExitCode() != 3 || json.Unmarshal(out, &results) != nil || len(results) != 1 || results[0].Sandbox.ID != id {
		c.t.Fatalf("partial batch did not retain success with exit 3: %v", err)
	}
}

func (c *contractCLI) checkStdinUpload(archive string) {
	c.t.Helper()
	data, err := os.ReadFile(archive)
	if err != nil {
		c.t.Fatal(err)
	}
	out, err := c.runInput(bytes.NewReader(data), "artifact", "upload", "--archive", "-")
	if err != nil {
		c.t.Fatal(err)
	}
	var receipt core.UploadedArtifact
	if json.Unmarshal(out, &receipt) != nil || receipt.FileName != "stdin.zip" || receipt.SizeBytes != int64(len(data)) || receipt.UploadID == "" {
		c.t.Fatal("stdin upload receipt did not match the archive")
	}
}

func (c *contractCLI) directClient() *foundry.Client {
	c.t.Helper()
	client, err := foundry.New(c.routes.url, c.directToken())
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(client.CloseIdleConnections)
	return client
}

func (c *contractCLI) directToken() string {
	c.t.Helper()
	return c.settings["FOUNDRY_TOKEN"]
}

func (c *contractCLI) checkUpgradeStub(created core.Created) {
	c.t.Helper()
	// CLI update deliberately stops before upload. Exercise its dormant client
	// method against the actual route using only this test's disposable resource.
	_, err := c.directClient().UpgradeDeployment(c.t.Context(), created.ID, created.Image.ArtifactID)
	if err == nil {
		c.t.Fatal("upgrade is now implemented; reconcile CLI preflight and extend the successful lifecycle checks")
	}
	failure := fault.From(err)
	if failure.Exit != 6 || failure.Status != 500 || failure.Code != "NOT_IMPLEMENTED" {
		c.t.Fatalf("upgrade contract changed; reconcile CLI preflight: %v", err)
	}
	c.t.Log("direct client POST /deployments/{id}/upgrade: HTTP 500 NOT_IMPLEMENTED (exit 6); CLI update sends no upgrade request")
}

func (c *contractCLI) verifyLongHistory(id string) {
	c.t.Helper()
	before := len(c.routes.snapshot())
	var detail core.Detail
	c.mustRun(&detail, "get", "--identifier", id)
	requests := c.routes.snapshot()[before:]
	if len(detail.Runs) <= 100 || !slices.ContainsFunc(requests, func(r recordedRequest) bool {
		return r.path == foundryurl.Paths().Runs().EscapedPath() && r.after && r.status == 200
	}) {
		c.t.Fatal("history fixture must have more than 100 runs and require cursor pagination")
	}
	ids := map[string]bool{}
	for _, run := range detail.Runs {
		if run.RunID == "" || ids[run.RunID] {
			c.t.Fatal("paginated run history contains an empty or duplicate run ID")
		}
		ids[run.RunID] = true
	}
	c.t.Logf("automatically selected deployment %s: cursor pagination returned %d distinct runs", id, len(detail.Runs))
}

func (c *contractCLI) checkIdentityCommands() {
	c.t.Helper()
	var identities []auth.Listing
	c.mustRun(&identities, "identity", "list")
	if !slices.ContainsFunc(identities, func(i auth.Listing) bool { return i.Selected }) {
		c.t.Fatal("identity list omitted selected credentials")
	}
	withKey := append(slices.Clone(c.env), "FOUNDRY_TOKEN="+c.settings["FOUNDRY_TOKEN"])
	result := runBinary(c.t, c.binary, withKey, []string{"login", "--print-env", "--shell", "sh"})
	export := strings.TrimSpace(result.stdout)
	const prefix = "export FOUNDRY_TOKEN='"
	if result.code != 0 || !strings.HasPrefix(export, prefix) || !strings.HasSuffix(export, "'") {
		c.t.Fatal("login --print-env failed or returned invalid shell output") // Never print the token.
	}
	token := strings.TrimSuffix(strings.TrimPrefix(export, prefix), "'")
	environment := *c
	environment.env = append(slices.Clone(c.env), "FOUNDRY_TOKEN="+token)
	var identity auth.Identity
	environment.mustRun(&identity, "identity", "show")
	if identity.Source != auth.SourceEnvironment || identity.Status != auth.StatusValid {
		c.t.Fatal("exported token was not selected")
	}
	environment.mustRun(nil, "list")
}

func (c *contractCLI) checkLogout() {
	c.t.Helper()
	var result struct{ Removed []auth.Identity }
	c.mustRun(&result, "logout")
	if len(result.Removed) != 1 {
		c.t.Fatal("logout did not remove this test's saved session")
	}
	c.expectExit(5, "list")
	c.mustRun(&result, "logout", "--all")
	if len(result.Removed) != 0 {
		c.t.Fatal("logout --all should find no remaining test sessions")
	}
}

func (c *contractCLI) assertBatchLookup(operation string, before int) {
	c.t.Helper()
	// One first page per batch invocation; continuation pages are allowed.
	lookups := 0
	for _, request := range c.routes.snapshot()[before:] {
		if request.method == "GET" && request.path == foundryurl.Paths().Deployments().EscapedPath() && !request.after {
			lookups++
		}
	}
	if lookups != 1 {
		c.t.Fatalf("batch %s performed %d name lookups, want one", operation, lookups)
	}
}

func (c *contractCLI) checkResources(id string, count int) {
	c.t.Helper()
	deployment, err := c.directClient().GetDeployment(c.t.Context(), id)
	if err != nil {
		c.t.Fatal(err)
	}
	var items []core.Sandbox
	deadline := time.Now().Add(90 * time.Second)
	for {
		c.mustRun(&items, "list", "--name", deployment.Name)
		if len(items) == 1 {
			c.checkResourceSnapshot(items[0])
		}
		if len(items) == 1 && len(items[0].Resources) == count && items[0].ResourcesStatus == "COMPLETE" && !slices.ContainsFunc(items[0].Resources, func(resource foundry.DeploymentResource) bool {
			return resource.State != "READY"
		}) {
			break
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("expected %d resources: %+v", count, items)
		}
		time.Sleep(time.Second)
	}
	c.checkPodResources(items[0].Resources)
	if _, err := time.Parse(time.RFC3339Nano, items[0].ResourcesObservedAt); err != nil {
		c.t.Fatalf("invalid resource observation time: %q", items[0].ResourcesObservedAt)
	}
	c.checkResourceAPI(id, deployment.Name, count)
	c.checkResourceTables(deployment.Name, count)
	items = nil
	c.mustRun(&items, "list", "--name", deployment.Name, "--without-resources")
	if len(items) != 1 || len(items[0].Resources) != 0 || items[0].ResourcesStatus != "" {
		c.t.Fatalf("without resources: %+v", items)
	}
	c.t.Logf("list resources: %d pods; joined CSV and --without-resources verified", count)
}

func (c *contractCLI) checkResourceTables(name string, count int) {
	c.t.Helper()
	result := runBinary(c.t, c.binary, c.env, []string{"list", "--name", name, "--csv"})
	rows, err := csv.NewReader(strings.NewReader(result.stdout)).ReadAll()
	if result.code != 0 || err != nil || len(rows) != max(1, count)+1 || rows[0][3] != "RESOURCE" {
		c.t.Fatalf("joined rows: %s %s %v", result.stdout, result.stderr, err)
	}
	result = runBinary(c.t, c.binary, c.env, []string{"list", "--name", name, "--without-resources", "--csv"})
	rows, err = csv.NewReader(strings.NewReader(result.stdout)).ReadAll()
	if result.code != 0 || err != nil || len(rows) != 2 || slices.Contains(rows[0], "RESOURCE") {
		c.t.Fatalf("unexpanded rows: %s %s %v", result.stdout, result.stderr, err)
	}
}

func (c *contractCLI) checkPodResources(resources []foundry.DeploymentResource) {
	c.t.Helper()
	names := make([]string, 0, len(resources))
	for _, resource := range resources {
		if resource.Kind != "POD" || !strings.HasPrefix(resource.Name, "pod-") || len(resource.Name) != 28 || resource.State != "READY" {
			c.t.Fatalf("unexpected pod resource: %+v", resource)
		}
		names = append(names, resource.Name)
	}
	if !slices.IsSorted(names) {
		c.t.Fatalf("resources not ordered by name: %v", names)
	}
}
