//go:build integration

package integration

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
	"github.com/google/uuid"
)

// Only backend provisioning differs. Every behavioral assertion is shared.
func contractSettings(t *testing.T, name string) map[string]string {
	t.Helper()
	if endpoint := os.Getenv("FOUNDRY_INTEG_URL"); endpoint != "" {
		values := map[string]string{}
		for _, key := range []string{"FOUNDRY_INTEG_URL", "FOUNDRY_TOKEN", "FOUNDRY_CONDUCTOR_URL", "FOUNDRY_WORKSPACE_ID", "FOUNDRY_TARGET", "FOUNDRY_INTEG_ARCHIVE"} {
			values[key] = os.Getenv(key)
		}
		if values["FOUNDRY_TOKEN"] == "" {
			t.Fatal("Foundry requires FOUNDRY_TOKEN with a copied API key")
		}
		return values
	}
	return newWiremockFixture(t, wiremock(t), name)
}

type wiremockFixture struct {
	t                           *testing.T
	server, prefix, token, name string
}

func newWiremockFixture(t *testing.T, server, name string) map[string]string {
	t.Helper()
	prefix := testurl.Paths().Contract(uuid.NewString()).EscapedPath()
	root := testutil.AppendPath(t, server, prefix)
	endpoints := testutil.Foundry(t, root)
	issuer := endpoints.UnversionedAPI().String()
	claims, err := json.Marshal(map[string]any{"iss": issuer, "sub": "app:contract", "exp": time.Now().Add(time.Hour).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	token := "eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString(claims) + ".fixture"
	f := &wiremockFixture{t: t, server: server, prefix: prefix, token: token, name: name}
	f.stub(map[string]any{"method": "ANY", "urlPathPattern": regexp.QuoteMeta(urlutil.PathPrefix(endpoints.VersionedAPI())) + ".*", "headers": map[string]any{"Authorization": map[string]any{"absent": true}}}, 401, map[string]string{"code": "UNAUTHORIZED", "detail": "Authentication required"}, "", "", 2)
	f.stub(f.request("GET", foundryurl.Paths().CurrentUser().EscapedPath()), 200, map[string]string{"id": "app:contract", "kind": "API_KEY", "tenantId": "0001"}, "", "", 2)
	f.artifacts()
	f.stub(f.request("GET", foundryurl.Paths().Workspaces().EscapedPath()), 200, map[string]any{"items": []any{map[string]string{"id": "workspace", "name": "demo", "state": "READY", "destinationName": "aws-k8s"}}}, "", "", 2)
	f.lifecycle()
	f.runtime()
	f.history()
	return map[string]string{"FOUNDRY_INTEG_URL": root, "FOUNDRY_CONDUCTOR_URL": issuer, "FOUNDRY_TOKEN": token, "FOUNDRY_TARGET": "demo", "FOUNDRY_INTEG_ARCHIVE": filepath.Join(testutil.Root(), "fixtures/archive/app.zip"), "backend": "wiremock"}
}

func (f *wiremockFixture) request(method, path string) map[string]any {
	return wiremockRequest(method, testutil.AppendPath(f.t, f.prefix, path), f.token)
}

func (f *wiremockFixture) stub(request map[string]any, status int, body any, state, next string, priority int) {
	f.t.Helper()
	mapping := map[string]any{"priority": priority, "request": request, "response": map[string]any{"status": status, "headers": map[string]string{"Content-Type": "application/json"}, "jsonBody": body}}
	if state != "" {
		mapping["scenarioName"] = f.prefix
		mapping["requiredScenarioState"] = state
	}
	if next != "" {
		mapping["newScenarioState"] = next
	}
	wiremockStub(f.t, f.server, mapping)
}

func fixtureObject(t *testing.T, name string) map[string]any {
	t.Helper()
	data := testutil.Fixture(t, name)
	var value map[string]any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

const historyDeploymentID = "0199a013-0001-7000-8000-000000000099"

func (f *wiremockFixture) artifacts() {
	ticket := fixtureObject(f.t, "upload-ticket")
	ticket["uploadUrl"] = testurl.New(*testutil.URL(f.t, testutil.AppendPath(f.t, f.server, f.prefix))).Upload().String()
	r := f.request("POST", foundryurl.Paths().GenerateUploadURL().EscapedPath())
	r["bodyPatterns"] = []any{map[string]any{"equalToJson": map[string]string{"workspaceId": "workspace"}}}
	f.stub(r, 200, ticket, "", "", 2)
	f.stub(map[string]any{"method": "PUT", "urlPath": testurl.New(*testutil.URL(f.t, f.prefix)).Upload().EscapedPath()}, 200, map[string]any{}, "", "", 2)
	r = f.request("POST", foundryurl.Paths().PrepareArtifact().EscapedPath())
	r["bodyPatterns"] = []any{map[string]any{"equalToJson": map[string]string{"uploadId": "signed-upload-token"}, "ignoreExtraElements": true}}
	f.stub(r, 202, fixtureObject(f.t, "prepare-accepted"), "", "", 2)
	f.polling(fixtureObject(f.t, "prepare-job"))
	artifact := fixtureObject(f.t, "artifact")
	artifact["workspaceId"] = "workspace"
	f.stub(f.request("GET", foundryurl.Paths().Artifact("0199a013-0001-7000-8000-000000000004").EscapedPath()), 200, artifact, "", "", 2)
}

func (f *wiremockFixture) deployment(id, name, state string, revision int) map[string]any {
	d := fixtureObject(f.t, "detail")
	d["id"], d["name"], d["workspaceId"] = id, name, "workspace"
	d["kind"] = contractDeploymentKind()
	d["desiredConfiguration"].(map[string]any)["destinationName"] = "aws-k8s"
	d["observed"].(map[string]any)["effectiveConfiguration"].(map[string]any)["destinationName"] = "aws-k8s"
	d["observed"].(map[string]any)["state"] = state
	d["observed"].(map[string]any)["activeRevisionId"] = fmt.Sprintf("0199a013-0001-7000-8000-%012d", 40+revision)
	d["desiredRevisionId"] = d["observed"].(map[string]any)["activeRevisionId"]
	for _, config := range []map[string]any{d["desiredConfiguration"].(map[string]any), d["observed"].(map[string]any)["effectiveConfiguration"].(map[string]any)} {
		config["capacity"].(map[string]any)["maxInstances"] = 5
		config["autoscaling"] = fixtureObject(f.t, "autoscaling")
		if revision >= 2 {
			config["capacity"].(map[string]any)["minInstances"] = 2
			config["capacity"].(map[string]any)["maxInstances"] = 2
		}
		if os.Getenv("FOUNDRY_INTEG_WORKER_AUTH") == "managed" {
			config["workerAuthentication"] = "MANAGED"
			config["taskDefNames"] = []string{"conductor_foundry_integration"}
		} else {
			delete(config, "taskDefNames")
		}
	}
	if state == "STOPPED" {
		d["desiredState"] = "STOPPED"
	}
	resources := []map[string]any{}
	if state == "READY" {
		for i := range revision {
			resources = append(resources, map[string]any{"kind": "POD", "name": fmt.Sprintf("pod-%024d", i+1), "state": "READY", "resources": fixtureObject(f.t, "resource-envelope")})
		}
	}
	latest := f.observationRun()
	if id == historyDeploymentID {
		latest = fixtureObject(f.t, "run")
		latest["runId"] = "0199a013-0001-7000-8000-000000001000"
	}
	d["latestRun"] = map[string]any{
		"runId": latest["runId"], "action": latest["action"], "state": latest["state"],
		"createdAt": latest["createdAt"], "updatedAt": latest["updatedAt"],
		"statusUrl": foundryurl.Paths().Run(latest["runId"].(string)).EscapedPath(),
	}
	d["resources"] = resources
	d["resourcesStatus"] = "COMPLETE"
	d["resourcesObservedAt"] = d["observed"].(map[string]any)["observedAt"]
	return d
}

func contractDeploymentKind() string {
	if os.Getenv("FOUNDRY_INTEG_WORKER_AUTH") == "managed" {
		return "WORKER"
	}
	return "TOOL"
}

func (f *wiremockFixture) lifecycle() {
	states := []struct {
		name, observed string
		revision       int
		intentVersion  int
	}{
		{"Started", "", 0, 0}, {"created", "READY", 1, 1}, {"scaled", "READY", 2, 2}, {"stopped", "STOPPED", 2, 3}, {"restarted", "READY", 2, 4}, {"deleted", "", 0, 5},
		{"created-pending", "READY", 1, 1}, {"scaled-pending", "READY", 2, 2}, {"stopped-pending", "STOPPED", 2, 3}, {"restarted-pending", "READY", 2, 4},
	}
	for _, state := range states {
		history := f.deployment(historyDeploymentID, "history-fixture", "READY", 1)
		items := []any{history}
		own := f.deployment(testutil.DeploymentID, f.name, state.observed, state.revision)
		own["intentVersion"] = state.intentVersion
		own["observed"].(map[string]any)["observedIntentVersion"] = state.intentVersion
		if strings.HasSuffix(state.name, "-pending") {
			own["resources"] = []any{}
			own["resourcesStatus"] = "UNKNOWN"
			delete(own, "resourcesObservedAt")
		}
		if state.revision > 0 {
			items = append(items, own)
		}
		f.listStub(f.request("GET", foundryurl.Paths().Deployments().EscapedPath()), items, state.name, 4)
		r := f.request("GET", foundryurl.Paths().Deployments().EscapedPath())
		r["queryParameters"] = map[string]any{foundryurl.QueryName: map[string]string{"equalTo": f.name}}
		found := []any{}
		if state.revision > 0 {
			found = append(found, own)
		}
		f.listStub(r, found, state.name, 2)
		for _, pattern := range []string{f.name + "*", strings.ToUpper(f.name) + "*"} {
			r = f.request("GET", foundryurl.Paths().Deployments().EscapedPath())
			query := map[string]any{foundryurl.QueryName: map[string]string{"equalTo": pattern}}
			if pattern != f.name+"*" {
				query[foundryurl.QueryIgnoreCase] = map[string]string{"equalTo": "true"}
			}
			r["queryParameters"] = query
			f.listStub(r, found, state.name, 2)
		}
		r = f.request("GET", foundryurl.Paths().Deployments().EscapedPath())
		r["queryParameters"] = map[string]any{foundryurl.QueryName: map[string]any{"matches": ".*-(missing|tags|missing-task-def-names)$"}}
		f.listStub(r, []any{}, state.name, 2)
		if state.revision > 0 {
			f.detailStub(testutil.DeploymentID, own, state.name)
			f.revisions(state.name, state.revision)
		} else {
			f.stub(f.request("GET", foundryurl.Paths().Deployment(testutil.DeploymentID).EscapedPath()), 404, map[string]string{"code": "NOT_FOUND", "message": "Not found"}, state.name, "", 2)
		}
	}
	f.detailStub(historyDeploymentID, f.deployment(historyDeploymentID, "history-fixture", "READY", 1), "")
	r := f.request("POST", foundryurl.Paths().Deployments().EscapedPath())
	r["bodyPatterns"] = []any{map[string]any{"matchesJsonPath": map[string]string{"expression": "$.name", "doesNotMatch": "^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$"}}}
	f.stub(r, 400, fixtureObject(f.t, "invalid-deployment-name"), "", "", 2)
	r = f.request("POST", foundryurl.Paths().Deployments().EscapedPath())
	r["bodyPatterns"] = []any{map[string]any{"equalToJson": map[string]any{
		"name": f.name + "-missing-task-def-names", "kind": "WORKER", "artifactId": "0199a013-0001-7000-8000-000000000004", "workspaceId": "workspace",
		"configuration": map[string]any{},
	}}}
	f.stub(r, 400, map[string]string{"code": "INVALID_REQUEST", "message": "WORKER deployments require taskDefNames"}, "", "", 2)
	f.mutation("POST", foundryurl.Paths().Deployments().EscapedPath(), "Started", "created", "accepted", "run")
	f.mutation("POST", foundryurl.Paths().ScaleDeployment(testutil.DeploymentID).EscapedPath(), "created", "scaled", "scale-accepted", "scale-run")
	f.mutation("POST", foundryurl.Paths().StopDeployment(testutil.DeploymentID).EscapedPath(), "scaled", "stopped", "stop-accepted", "stop-run")
	f.mutation("POST", foundryurl.Paths().StartDeployment(testutil.DeploymentID).EscapedPath(), "stopped", "restarted", "start-accepted", "start-run")
	// Cleanup must also work when a behavioral assertion fails midway.
	f.mutation("DELETE", foundryurl.Paths().Deployment(testutil.DeploymentID).EscapedPath(), "created", "deleted", "delete-accepted", "delete-run")
	for _, state := range []string{"scaled", "stopped", "restarted", "created-pending", "scaled-pending", "stopped-pending", "restarted-pending"} {
		f.stub(f.request("DELETE", foundryurl.Paths().Deployment(testutil.DeploymentID).EscapedPath()), 202, fixtureObject(f.t, "delete-accepted"), state, "deleted", 2)
	}
	f.stub(f.request("POST", foundryurl.Paths().UpgradeDeployment(testutil.DeploymentID).EscapedPath()), 500, map[string]any{"code": "NOT_IMPLEMENTED", "category": "UNAVAILABLE", "retryable": false, "message": "Not implemented"}, "", "", 2)
}

func (f *wiremockFixture) mutation(method, path, state, next, receipt, run string) {
	r := f.request(method, path)
	if next == "scaled" {
		r["bodyPatterns"] = []any{map[string]any{"equalToJson": map[string]int{"replicas": 2}}}
	}
	if next == "created" {
		configuration := map[string]any{}
		if os.Getenv("FOUNDRY_INTEG_WORKER_AUTH") == "managed" {
			configuration["workerAuthentication"] = "MANAGED"
			configuration["taskDefNames"] = []string{"conductor_foundry_integration"}
		}
		r["bodyPatterns"] = []any{map[string]any{"equalToJson": map[string]any{
			"name": f.name, "kind": contractDeploymentKind(), "artifactId": "0199a013-0001-7000-8000-000000000004", "workspaceId": "workspace",
			"configuration": configuration,
		}}}
	}
	if next != "created" && next != "deleted" {
		f.rejectBusyOnce(r)
	}
	if next != "deleted" {
		next += "-pending"
	}
	f.stub(r, 202, fixtureObject(f.t, receipt), state, next, 2)
	result := fixtureObject(f.t, run)
	f.polling(result)
}

func (f *wiremockFixture) rejectBusyOnce(request map[string]any) {
	wiremockStub(f.t, f.server, map[string]any{
		"priority": 1, "request": request,
		"scenarioName": testurl.New(*testutil.URL(f.t, f.prefix)).Busy(uuid.NewString()).String(), "requiredScenarioState": "Started", "newScenarioState": "available",
		"response": map[string]any{
			"status": 400, "headers": map[string]string{"Content-Type": "application/problem+json"},
			"jsonBody": fixtureObject(f.t, "deployment-busy"),
		},
	})
}

func (f *wiremockFixture) revisions(state string, active int) {
	items := []any{}
	for version := 1; version <= active; version++ {
		r := fixtureObject(f.t, "revision")
		r["id"] = fmt.Sprintf("0199a013-0001-7000-8000-%012d", 40+version)
		r["revision"] = fmt.Sprintf("v%d", version)
		config := r["configuration"].(map[string]any)
		config["destinationName"] = "aws-k8s"
		config["capacity"].(map[string]any)["minInstances"] = version
		config["capacity"].(map[string]any)["maxInstances"] = version
		config["autoscaling"] = fixtureObject(f.t, "autoscaling")
		if version == 1 {
			config["capacity"].(map[string]any)["maxInstances"] = 5
		}
		if os.Getenv("FOUNDRY_INTEG_WORKER_AUTH") == "managed" {
			config["workerAuthentication"] = "MANAGED"
			config["taskDefNames"] = []string{"conductor_foundry_integration"}
		} else {
			delete(config, "taskDefNames")
		}
		items = append(items, r)
	}
	f.stub(f.request("GET", foundryurl.Paths().Revisions(testutil.DeploymentID).EscapedPath()), 200, map[string]any{"items": items}, state, "", 2)
}

func (f *wiremockFixture) observationRun() map[string]any {
	observation := fixtureObject(f.t, "run")
	observation["runId"] = "0199a013-0001-7000-8000-000000000098"
	observation["state"], observation["action"], observation["createdAt"] = "RUNNING", "OBSERVE_DEPLOYMENT", "2026-10-02T12:00:00Z"
	observation["updatedAt"] = observation["createdAt"]
	observation["completedAt"], observation["result"] = nil, nil
	return observation
}

func (f *wiremockFixture) history() {
	// Live observation can be RUNNING even though the mutation's run succeeded.
	observation := f.observationRun()
	r := f.request("GET", foundryurl.Paths().Runs().EscapedPath())
	r["queryParameters"] = map[string]any{foundryurl.QueryResourceID: map[string]string{"equalTo": testutil.DeploymentID}}
	f.stub(r, 200, map[string]any{"items": []any{fixtureObject(f.t, "run"), observation}}, "", "", 2)
	items := []any{}
	for i := range 101 {
		run := fixtureObject(f.t, "run")
		run["runId"] = fmt.Sprintf("0199a013-0001-7000-8000-%012d", 1000+i)
		run["subject"].(map[string]any)["id"] = historyDeploymentID
		items = append(items, run)
	}

	for _, size := range []int{25, 100} {
		for offset := 0; offset < len(items); offset += size {
			end := min(offset+size, len(items))
			next := ""
			if end < len(items) {
				next = fmt.Sprintf("history-offset-%d", end)
			}
			after := map[string]any{"absent": true}
			if offset > 0 {
				after = map[string]any{"equalTo": fmt.Sprintf("history-offset-%d", offset)}
			}
			limit := map[string]any{"absent": true}
			if size == 100 {
				limit = map[string]any{"equalTo": "100"}
			}
			r := f.request("GET", foundryurl.Paths().Runs().EscapedPath())
			r["queryParameters"] = map[string]any{foundryurl.QueryResourceID: map[string]string{"equalTo": historyDeploymentID}, foundryurl.QueryLimit: limit, foundryurl.QueryAfter: after}
			f.stub(r, 200, map[string]any{"items": items[offset:end], "nextCursor": next}, "", "", 2)
		}
	}
}

// Durable runs are accepted before completion. WireMock returns RUNNING once,
// then SUCCEEDED, requiring the same repeated polling used by a real server.
func (f *wiremockFixture) polling(result map[string]any) {
	id := result["runId"].(string)
	running := maps.Clone(result)
	running["state"], running["result"], running["completedAt"] = "RUNNING", nil, nil
	for _, step := range []struct {
		state string
		body  map[string]any
	}{{"Started", running}, {"complete", result}} {
		wiremockStub(f.t, f.server, map[string]any{"priority": 2, "request": f.request("GET", foundryurl.Paths().Run(id).EscapedPath()), "scenarioName": urlutil.Join(url.URL{Path: f.prefix}, id).String(), "requiredScenarioState": step.state, "newScenarioState": "complete", "response": map[string]any{"status": 200, "headers": map[string]string{"Content-Type": "application/json"}, "jsonBody": step.body}})
	}
}

func (f *wiremockFixture) listStub(request map[string]any, items []any, state string, priority int) {
	without := make([]any, 0, len(items))
	for _, item := range items {
		without = append(without, withoutDeploymentResources(item.(map[string]any)))
	}
	f.stub(request, 200, map[string]any{"items": without}, state, "", priority)
	request = maps.Clone(request)
	query, _ := request["queryParameters"].(map[string]any)
	query = maps.Clone(query)
	if query == nil {
		query = map[string]any{}
	}
	query[foundryurl.QueryWithResources] = map[string]string{"equalTo": "true"}
	request["queryParameters"] = query
	f.stub(request, 200, map[string]any{"items": items}, state, resourceSnapshotState(state), priority-1)
}

func (f *wiremockFixture) detailStub(id string, deployment map[string]any, state string) {
	request := f.request("GET", foundryurl.Paths().Deployment(id).EscapedPath())
	f.stub(request, 200, withoutDeploymentResources(deployment), state, "", 2)
	request["queryParameters"] = map[string]any{foundryurl.QueryWithResources: map[string]string{"equalTo": "true"}}
	f.stub(request, 200, deployment, state, resourceSnapshotState(state), 1)
}

func resourceSnapshotState(state string) string {
	if next, pending := strings.CutSuffix(state, "-pending"); pending {
		return next
	}
	return ""
}

func withoutDeploymentResources(deployment map[string]any) map[string]any {
	d := maps.Clone(deployment)
	delete(d, "resources")
	delete(d, "resourcesStatus")
	delete(d, "resourcesObservedAt")
	return d
}
