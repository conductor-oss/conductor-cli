package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestStableLifecycleCommands(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"start", "stop", "scale", "delete"} {
		for _, wait := range []bool{false, true} {
			for _, batch := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/wait=%t/batch=%t", operation, wait, batch), func(t *testing.T) {
					t.Parallel()
					testLifecycleCommand(t, operation, wait, batch)
				})
			}
		}
	}
}

func testLifecycleCommand(t *testing.T, operation string, wait, batch bool) {
	t.Helper()
	server := testutil.NewServer(t)
	args := []string{operation, "--name", "demo", "--json"}
	mutation := "POST " + lifecyclePath(operation)
	if operation == "scale" {
		args = append(args, "--replicas", "2")
	}
	if operation == "delete" {
		args = append(args, "--yes")
		mutation = "DELETE " + lifecyclePath(operation)
	}
	if wait {
		args = append(args, "--wait")
	}
	if batch {
		args[2] = "-"
	}
	code, out, stderr := invoke(t, server.URL, args, "demo\ndemo\n")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var results []core.Accepted
	if !batch {
		out = "[" + out + "]"
	}
	if err := json.Unmarshal([]byte(out), &results); err != nil {
		t.Fatal(err)
	}
	wantCount := 1
	if batch {
		wantCount = 2
	}
	if len(results) != wantCount {
		t.Fatalf("results=%s", out)
	}
	for _, result := range results {
		checkLifecycleResult(t, operation, "demo", result, wait)
	}
	if !slices.Contains(server.Log(), mutation) {
		t.Fatalf("missing mutation: %v", server.Log())
	}
	polled := slices.Contains(server.Log(), "GET "+foundryurl.Paths().Run(results[0].RunID).EscapedPath())
	if polled != wait {
		t.Fatalf("polling=%t, wait=%t: %v", polled, wait, server.Log())
	}
}

func checkLifecycleResult(t *testing.T, operation, identifier string, result core.Accepted, wait bool) {
	t.Helper()
	if result.Identifier != identifier || result.ID != testutil.DeploymentID || result.RunID == "" {
		t.Fatalf("result=%+v", result)
	}
	if wait {
		action := strings.ToUpper(operation)
		if operation == "delete" {
			action = "DELETE_DEPLOYMENT"
		}
		if result.State != "SUCCEEDED" || result.Run == nil || result.Run.RunID != result.RunID || result.Run.Action != action {
			t.Fatalf("wait result=%+v", result)
		}
	} else if result.State != "ACCEPTED" || result.Run != nil {
		t.Fatalf("acceptance=%+v", result)
	}
}

func TestLifecycleWaitFailure(t *testing.T) {
	for _, operation := range []string{"start", "stop", "scale"} {
		t.Run(operation, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "POST " + lifecyclePath(operation):
					w.WriteHeader(http.StatusAccepted)
					_, _ = w.Write(testutil.Fixture(t, "accepted"))
				case "GET " + foundryurl.Paths().Run(testutil.RunID).EscapedPath():
					_, _ = w.Write([]byte(`{"runId":"` + testutil.RunID + `","state":"FAILED","error":{"code":"QUOTA_EXCEEDED","message":"Insufficient capacity","correlationId":"trace"}}`))
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			args := []string{operation, "--identifier", testutil.DeploymentID, "--wait", "--json"}
			if operation == "scale" {
				args = append(args, "--replicas", "2")
			}
			code, out, stderr := invoke(t, server.URL, args, "")
			if code != 8 || out != "" || !strings.Contains(stderr, "QUOTA_EXCEEDED") || !strings.Contains(stderr, "trace") {
				t.Fatalf("exit=%d out=%s stderr=%s", code, out, stderr)
			}
		})
	}
}

func lifecyclePath(operation string) string {
	routes := foundryurl.Paths()
	switch operation {
	case "start":
		return routes.StartDeployment(testutil.DeploymentID).EscapedPath()
	case "stop":
		return routes.StopDeployment(testutil.DeploymentID).EscapedPath()
	case "scale":
		return routes.ScaleDeployment(testutil.DeploymentID).EscapedPath()
	case "delete":
		return routes.Deployment(testutil.DeploymentID).EscapedPath()
	default:
		panic("unexpected lifecycle operation: " + operation)
	}
}

func TestDeployWaitPolicy(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		flags []string
		wait  bool
	}{
		{"default", nil, false},
		{"wait", []string{"--wait"}, true},
		{"wait false", []string{"--wait=false"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := testutil.NewServer(t)
			args := []string{"deploy", "--name", "new-demo", "--archive", filepath.Join(testutil.Root(), "fixtures/archive/app.zip"), "--target", "default", "--json"}
			code, out, stderr := invoke(t, server.URL, append(args, tc.flags...), "")
			if code != 0 {
				t.Fatalf("exit=%d stderr=%s", code, stderr)
			}
			var result core.Created
			if err := json.Unmarshal([]byte(out), &result); err != nil {
				t.Fatal(err)
			}
			checkLifecycleResult(t, "create_deployment", "new-demo", result.Accepted, tc.wait)
			var preparation foundry.Accepted
			if err := json.Unmarshal(testutil.Fixture(t, "prepare-accepted"), &preparation); err != nil {
				t.Fatal(err)
			}
			requests := server.Log()
			if !slices.Contains(requests, "GET "+foundryurl.Paths().Run(preparation.RunID).EscapedPath()) || result.Image.Digest == "" {
				t.Fatalf("missing artifact preparation: result=%+v requests=%v", result, requests)
			}
			if polled := slices.Contains(requests, "GET "+foundryurl.Paths().Run(result.RunID).EscapedPath()); polled != tc.wait {
				t.Fatalf("deployment polling=%t wait=%t: %v", polled, tc.wait, requests)
			}
		})
	}
}
