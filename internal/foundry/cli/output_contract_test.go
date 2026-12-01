package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
	"gopkg.in/yaml.v3"
)

// Command contracts cover headers and cells. Exact table layout belongs to
// render tests; these cases still exercise the default production output path.
func TestDefaultOutputContract(t *testing.T) {
	t.Parallel()
	archive := filepath.Join(testutil.Root(), "fixtures/archive/app.zip")
	cases := []struct {
		name  string
		args  []string
		input string
		exit  int
	}{
		{"sandbox-deploy", []string{"deploy", "--task-def-names", "conductor_foundry_integration", "-n", "demo-new", "-a", archive, "-t", "default"}, "", 0},
		{"sandbox-deploy-wait", []string{"deploy", "--task-def-names", "conductor_foundry_integration", "-n", "demo-new", "-a", archive, "-t", "default", "--wait"}, "", 0},
		{"artifact-upload", []string{"artifact", "upload", "-a", archive, "--workspace-id", "workspace"}, "", 0},
		{"sandbox-get", []string{"get", "-n", "demo"}, "", 0},
		{"sandbox-list", []string{"list"}, "", 0},
		{"workspace-list", []string{"workspace", "list"}, "", 0},
		{"workspace-create", []string{"workspace", "create", "--name", "demo", "--profile-id", "0199a013-0001-7000-8000-000000000031", "--profile-version", "2", "--destination-name", "local-k8s"}, "", 0},
		{"sandbox-list-without-resources", []string{"list", "--without-resources"}, "", 0},
		{"sandbox-list-filtered", []string{"list", "-n", "demo*"}, "", 0},
		{"sandbox-status", []string{"status", "-n", "demo"}, "", 0},
		{"sandbox-start", []string{"start", "-n", "demo"}, "", 0},
		{"sandbox-stop", []string{"stop", "-n", "demo"}, "", 0},
		{"sandbox-scale", []string{"scale", "-n", "demo", "-r", "2"}, "", 0},
		{"sandbox-delete", []string{"delete", "-n", "demo", "-y"}, "", 0},
		{"sandbox-batch", []string{"get", "-n", "-"}, "demo\ndemo\n", 0},
		{"sandbox-versions", []string{"list-versions", "-n", "demo"}, "", 0},
		{"sandbox-update", []string{"update", "-n", "demo", "-a", archive}, "", 6},
		{"sandbox-rollback", []string{"rollback", "-n", "demo", "--version", "1"}, "", 6},
		{"snapshot-take", []string{"take-snapshot", "-n", "demo"}, "", 6},
		{"snapshot-resume", []string{"resume-snapshot", "-n", "demo", "--snapshot-name", "before"}, "", 6},
		{"snapshot-list", []string{"list-snapshots", "-n", "demo"}, "", 6},
		{"tag-list", []string{"list-tags", "-n", "demo"}, "", 6},
		{"tag-add", []string{"add-tag", "-n", "demo", "a=b"}, "", 6},
		{"tag-delete", []string{"delete-tag", "-n", "demo", "a"}, "", 6},
		{"runs-list", []string{"runs", "list"}, "", 0},
		{"runs-get", []string{"runs", "get", "-i", testutil.RunID}, "", 0},
		{"runs-monitor", []string{"runs", "get", "-i", testutil.RunID, "-m"}, "", 0},
		{"runs-cancel", []string{"runs", "cancel", "-i", testutil.RunID}, "", 0},
		{"login", []string{"login"}, "", 0},
		{"identity-show", []string{"identity", "show"}, "", 0},
		{"identity-list", []string{"identity", "list"}, "", 0},
		{"logout", []string{"logout"}, "", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := outputBackend(t)
			env := loginEnv(t, server.URL)
			env["FOUNDRY_TOKEN"] = "golden-token"
			if tc.name == "logout" {
				expectCommand(t, []string{"login"}, env, 0)
			}
			args := append([]string{"--no-progress", "--ascii", "--color", "never", "--timezone", "utc"}, tc.args...)
			var out, stderr bytes.Buffer
			code := run(context.Background(), args, Streams{In: strings.NewReader(tc.input), Out: &out, Err: &stderr}, env, loginDirs(env))
			if code != tc.exit {
				t.Fatalf("exit=%d want=%d stdout=%s stderr=%s", code, tc.exit, out.String(), stderr.String())
			}
			got := out.String()
			if tc.exit != 0 {
				if got != "" {
					t.Fatal("failed command emitted success output")
				}
				got = stderr.String()
			} else if stderr.Len() != 0 {
				t.Fatal(stderr.String())
			}
			checkOutputCells(t, tc.name, got, server.URL)
		})
	}
}

type outputCells struct {
	Headers []string   `yaml:"headers"`
	Rows    [][]string `yaml:"rows"`
}

func checkOutputCells(t *testing.T, name, output, origin string) {
	t.Helper()
	cells := testutil.TableCells(t, output)
	for _, row := range cells {
		for i := range row {
			row[i] = strings.ReplaceAll(row[i], origin, urlutil.Origin(urlutil.HTTPS, testurl.ExampleHost).String())
		}
	}
	if len(cells) == 0 {
		t.Fatal("missing output headers")
	}
	got := outputCells{Headers: cells[0], Rows: cells[1:]}
	path := filepath.Join("testdata", "output", name+".yaml")
	if os.Getenv("FOUNDRY_UPDATE_GOLDENS") == "1" {
		data, err := yaml.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want outputCells
	if err := yaml.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		actual, err := yaml.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		t.Fatalf("output cells changed for %s\nwant:\n%s\ngot:\n%s", name, data, actual)
	}
}

func outputBackend(t *testing.T) *httptest.Server {
	t.Helper()
	backend := testutil.NewServer(t)
	endpoint, err := url.Parse(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(endpoint)
	proxy.ModifyResponse = func(resp *http.Response) error {
		if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Request.URL.Path, foundryurl.Paths().Runs().EscapedPath()) {
			return nil
		}
		original := resp.Body
		defer func() { _ = original.Close() }()
		var body map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			return err
		}
		if items, ok := body["items"].([]any); ok {
			for _, item := range items {
				addOutputStages(item.(map[string]any))
			}
		} else {
			addOutputStages(body)
		}
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		resp.Body = io.NopCloser(bytes.NewReader(data))
		resp.ContentLength = int64(len(data))
		resp.Header.Del("Content-Length")
		return nil
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET " + foundryurl.Paths().CurrentUser().EscapedPath():
			_, _ = io.WriteString(w, `{"id":"app:golden","kind":"API_KEY","tenantId":"0001"}`)
		case "POST " + foundryurl.Paths().CancelRun(testutil.RunID).EscapedPath():
			_, _ = w.Write(testutil.Fixture(t, "accepted"))
		default:
			proxy.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func addOutputStages(run map[string]any) {
	run["stages"] = []any{
		map[string]string{"stageId": "stage-a", "action": "BUILD", "state": "SUCCEEDED", "createdAt": "2026-10-01T12:00:00Z", "updatedAt": "2026-10-01T12:00:01Z", "completedAt": "2026-10-01T12:00:01Z"},
		map[string]string{"stageId": "stage-b", "action": "DEPLOY", "state": "SUCCEEDED", "createdAt": "2026-10-01T12:00:02Z", "updatedAt": "2026-10-01T12:00:03Z", "completedAt": "2026-10-01T12:00:03Z"},
	}
}
