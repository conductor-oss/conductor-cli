package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func TestExplicitSandboxSelectors(t *testing.T) {
	const namedID = "22222222-2222-4222-8222-222222222222"
	for _, tc := range []struct {
		name  string
		args  []string
		input string
		ids   []string
		lists int
		exit  int
	}{
		{"UUID-shaped name", []string{"get", "--name", testutil.DeploymentID}, "", []string{namedID}, 1, 0},
		{"UUID", []string{"get", "--identifier", testutil.DeploymentID}, "", []string{testutil.DeploymentID}, 0, 0},
		{"short name", []string{"get", "-n", testutil.DeploymentID}, "", []string{namedID}, 1, 0},
		{"short UUID", []string{"get", "-i", testutil.DeploymentID}, "", []string{testutil.DeploymentID}, 0, 0},
		{"UUID-shaped missing name", []string{"get", "--name", namedID}, "", nil, 1, 3},
		{"name batch", []string{"get", "--name", "-"}, testutil.DeploymentID + "\ndemo\n", []string{namedID, testutil.DeploymentID}, 2, 0},
		{"UUID batch", []string{"get", "--identifier", "-"}, testutil.DeploymentID + "\n" + namedID + "\n", []string{testutil.DeploymentID, namedID}, 0, 0},
		{"invalid UUID batch item", []string{"get", "--identifier", "-"}, "demo\n" + testutil.DeploymentID + "\n", []string{testutil.DeploymentID}, 0, 2},
		{"name batch missing item", []string{"get", "--name", "-"}, "missing\n" + testutil.DeploymentID + "\n", []string{namedID}, 2, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var readIDs []string
			lists := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.URL.Path == foundryurl.Paths().Deployments().EscapedPath():
					lists++
					_ = json.NewEncoder(w).Encode(foundry.Page[foundry.Deployment]{Items: []foundry.Deployment{
						{ID: namedID, Name: testutil.DeploymentID, Kind: "WORKER"},
						{ID: testutil.DeploymentID, Name: "demo", Kind: "WORKER"},
					}})
				case strings.HasPrefix(r.URL.Path, urlutil.PathPrefix(foundryurl.Paths().Deployments())):
					id := strings.TrimPrefix(r.URL.Path, urlutil.PathPrefix(foundryurl.Paths().Deployments()))
					readIDs = append(readIDs, id)
					_ = json.NewEncoder(w).Encode(foundry.Deployment{ID: id, Kind: "WORKER"})
				case r.URL.Path == foundryurl.Paths().Runs().EscapedPath():
					_ = json.NewEncoder(w).Encode(foundry.Page[foundry.Run]{Items: []foundry.Run{}})
				default:
					t.Errorf("unexpected request: %s", r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			args := append([]string{"--json"}, tc.args...)
			code, out, stderr := invoke(t, server.URL, args, tc.input)
			if code != tc.exit {
				t.Fatalf("exit=%d want=%d stderr=%s", code, tc.exit, stderr)
			}
			ids := selectorResultIDs(t, out, tc.input != "", code)
			if !slices.Equal(ids, tc.ids) {
				t.Fatalf("result IDs=%v want=%v", ids, tc.ids)
			}
			mu.Lock()
			defer mu.Unlock()
			if lists != tc.lists || len(readIDs) != len(tc.ids) {
				t.Fatalf("list requests=%d, read IDs=%v", lists, readIDs)
			}
		})
	}
}

func TestSandboxSelectorUsage(t *testing.T) {
	for _, args := range [][]string{
		{"get"},
		{"get", "--identifier", "demo"},
		{"get", "--identifier", ""},
		{"get", "--name", ""},
		{"get", "--name", "demo", "--identifier", testutil.DeploymentID},
		{"get", "--name", "", "--identifier", testutil.DeploymentID},
		{"deploy", "--task-def-names", "conductor_foundry_integration", "--identifier", testutil.DeploymentID, "--archive", "missing.zip"},
		{"list", "--identifier", testutil.DeploymentID},
		{"update", "--identifier", "demo", "--archive", "missing.zip"},
		{"delete", "--identifier", "demo", "--yes"},
		{"deploy", "--task-def-names", "conductor_foundry_integration", "--name", "-", "--archive", "-"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("invalid selector caused a request: %s", r.URL)
				w.WriteHeader(http.StatusInternalServerError)
			}))
			defer server.Close()
			code, out, stderr := invoke(t, server.URL, args, "")
			if code != 2 || out != "" || stderr == "" {
				t.Fatalf("exit=%d stdout=%s stderr=%s", code, out, stderr)
			}
		})
	}
}

func selectorResultIDs(t *testing.T, out string, batch bool, code int) []string {
	t.Helper()
	var results []core.Detail
	if batch {
		if err := json.Unmarshal([]byte(out), &results); err != nil {
			t.Fatal(err)
		}
	} else if code == 0 {
		var result core.Detail
		if err := json.Unmarshal([]byte(out), &result); err != nil {
			t.Fatal(err)
		}
		results = append(results, result)
	}
	var ids []string
	for _, result := range results {
		ids = append(ids, result.Sandbox.ID)
	}
	return ids
}

func TestDeleteUUIDShapedName(t *testing.T) {
	const namedID = "22222222-2222-4222-8222-222222222222"
	for _, answer := range []string{"yes\n", "no\n"} {
		t.Run(strings.TrimSpace(answer), func(t *testing.T) {
			var deletes atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.Path {
				case "GET " + foundryurl.Paths().Deployments().EscapedPath():
					_ = json.NewEncoder(w).Encode(foundry.Page[foundry.Deployment]{Items: []foundry.Deployment{
						{ID: namedID, Name: testutil.DeploymentID, Kind: "WORKER"},
					}})
				case "DELETE " + foundryurl.Paths().Deployment(namedID).EscapedPath():
					deletes.Add(1)
					_ = json.NewEncoder(w).Encode(foundry.Accepted{
						RunID: testutil.RunID, State: "ACCEPTED",
						Subject: foundry.ResourceReference{ID: namedID, Kind: "DEPLOYMENT"},
					})
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			var out, stderr bytes.Buffer
			args := []string{"delete", "--name", testutil.DeploymentID, "--wait=false", "--json", "--no-progress"}
			env := map[string]string{"FOUNDRY_URL": server.URL, "FOUNDRY_CONFIG": testutil.Config(t, "")}
			code := Run(t.Context(), args, Streams{In: strings.NewReader(answer), Out: &out, Err: &stderr, InTTY: true, ErrTTY: true}, env)
			if code != 0 || !strings.Contains(stderr.String(), "Delete sandbox "+testutil.DeploymentID+" ("+namedID+")?") {
				t.Fatalf("exit=%d stderr=%s", code, stderr.String())
			}
			if answer == "yes\n" {
				var receipt core.Accepted
				if deletes.Load() != 1 || json.Unmarshal(out.Bytes(), &receipt) != nil || receipt.ID != namedID || receipt.Identifier != testutil.DeploymentID {
					t.Fatalf("unexpected deletion receipt: %s", out.String())
				}
			} else if deletes.Load() != 0 || out.Len() != 0 {
				t.Fatalf("declined deletion: requests=%d stdout=%s", deletes.Load(), out.String())
			}
		})
	}
}
