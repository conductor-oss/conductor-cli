package core

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func service(t *testing.T, handler http.HandlerFunc) *Service {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	api, err := foundry.New(server.URL, "foundry-secret")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.CloseIdleConnections)
	return &Service{API: api, Connection: config.Connection{WorkspaceID: "workspace"}}
}
func respond(t *testing.T, w http.ResponseWriter, name string) {
	t.Helper()
	_, _ = w.Write(testutil.Fixture(t, name))
}
func makeZIP(t *testing.T, names ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, name := range names {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte("content")); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestArchiveValidation(t *testing.T) {
	cases := []struct {
		names []string
		fail  bool
	}{
		{[]string{"app.jar"}, false}, {[]string{"META-INF/MANIFEST.MF"}, true},
		{[]string{"META-INF/MANIFEST.MF", "build-spec.yaml"}, true},
		{[]string{"build-spec.yaml", "worker.py"}, false},
		{[]string{"build-spec.yml", "app.pex"}, false},
		{[]string{"build-spec.json", "app.pyz"}, false},
		{[]string{"build-spec.yml", "build-spec.yaml"}, true},
		{[]string{"build-spec.json", "build-spec.yaml"}, true},
		{[]string{"build-spec.json", "build-spec.yml"}, true},
		{[]string{"build-spec.yaml", "build-spec.yaml"}, true},
		{[]string{"build-spec.yml", "build-spec.yml"}, true},
		{[]string{"build-spec.json", "build-spec.json"}, true}, {nil, true},
	}
	for _, c := range cases {
		t.Run(strings.Join(c.names, ","), func(t *testing.T) {
			data := makeZIP(t, c.names...)
			a, err := spool(context.Background(), ArchiveSource{Reader: bytes.NewReader(data), FileName: "stdin.zip"})
			if (err != nil) != c.fail {
				t.Fatalf("error=%v", err)
			}
			if err != nil {
				return
			}
			defer a.close()
			if a.size != int64(len(data)) || len(a.digest) != 64 {
				t.Fatalf("archive: %+v", a)
			}
		})
	}
}
func TestPaginationScopeAndAmbiguity(t *testing.T) {
	s := service(t, func(w http.ResponseWriter, r *http.Request) {
		var page foundry.Page[foundry.Deployment]
		if err := json.Unmarshal(testutil.Fixture(t, "deployments"), &page); err != nil {
			t.Error(err)
		}
		if r.URL.Query().Get(foundryurl.QueryAfter) == "" {
			page.NextCursor = "second"
		}
		_ = json.NewEncoder(w).Encode(page)
	})
	_, err := s.Resolve(context.Background(), Selector{Name: "demo"})
	if err == nil || fault.From(err).Exit != 4 {
		t.Fatalf("ambiguity: %v", err)
	}
	items, err := s.List(context.Background(), ListRequest{})
	if err != nil || len(items) != 2 {
		t.Fatalf("pagination: %d %v", len(items), err)
	}
}
func TestRepeatedCursor(t *testing.T) {
	s := service(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"items":[],"nextCursor":"same"}`)
	})
	_, err := s.List(context.Background(), ListRequest{})
	if err == nil || !strings.Contains(err.Error(), "repeated") {
		t.Fatalf("cursor: %v", err)
	}
}
func TestBoundedOrderedParallel(t *testing.T) {
	var active, peak atomic.Int32
	inputs := make([]int, 20)
	for i := range inputs {
		inputs[i] = i
	}
	results := Parallel(context.Background(), inputs, 4, func(_ context.Context, n int) (int, error) {
		a := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); a > old; old = peak.Load() {
			if peak.CompareAndSwap(old, a) {
				break
			}
		}
		time.Sleep(time.Duration(20-n) * time.Millisecond)
		return n, nil
	})
	if peak.Load() > 4 || peak.Load() < 2 {
		t.Fatalf("peak=%d", peak.Load())
	}
	for i, result := range results {
		if result.Value != i {
			t.Fatal("reordered batch")
		}
	}
}
func TestRunFailureTimeoutAndCancellation(t *testing.T) {
	for _, state := range []string{"FAILED", "CANCELLED", "OUTCOME_UNKNOWN", "FUTURE_STATE"} {
		t.Run(state, func(t *testing.T) {
			s := service(t, func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(foundry.Run{RunID: testutil.RunID, State: state})
			})
			_, err := s.waitRun(context.Background(), testutil.RunID, WaitPolicy{Enabled: true, Timeout: 20 * time.Millisecond}, time.Time{})
			want := 8
			if state == "OUTCOME_UNKNOWN" || state == "FUTURE_STATE" {
				want = 7
			}
			if err == nil || fault.From(err).Exit != want {
				t.Fatalf("state %s: %v", state, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := service(t, func(http.ResponseWriter, *http.Request) { t.Error("request after cancellation") })
	_, err := s.observeRun(ctx, "Wait", "job", time.Second, time.Now().Add(time.Hour))
	if fault.From(err).Exit != 130 {
		t.Fatalf("cancel: %v", err)
	}
}
func TestWaitReportsRunProgress(t *testing.T) {
	var polls atomic.Int32
	s := service(t, func(w http.ResponseWriter, _ *http.Request) {
		switch polls.Add(1) {
		case 1, 2:
			_, _ = io.WriteString(w, `{"runId":"job","state":"RUNNING","progress":{"phase":"CREATE_DEPLOYMENT","message":"RUNNING"}}`)
		default:
			_, _ = io.WriteString(w, `{"runId":"job","state":"SUCCEEDED"}`)
		}
	})
	var events []string
	s.Events = func(e Event) { events = append(events, e.Step+": "+e.Message) }
	r, err := s.waitRun(context.Background(), "job", WaitPolicy{Enabled: true, Timeout: 10 * time.Second}, time.Time{})
	want := []string{"Wait: Run job: waiting for status", "Wait: RUNNING (CREATE_DEPLOYMENT)", "Wait: SUCCEEDED"}
	if err != nil || r.State != "SUCCEEDED" || !slices.Equal(events, want) {
		t.Fatalf("run=%+v err=%v events=%q", r, err, events)
	}
}
func TestArtifactNameIsUniqueAndBounded(t *testing.T) {
	if a, b := artifactName("demo"), artifactName("demo"); a == b || !strings.HasPrefix(a, "demo-") || len(a) != len("demo-")+12 {
		t.Fatalf("names: %q %q", a, b)
	}
	long := artifactName(strings.Repeat("\U0001F600", 100))
	if n := len(utf16.Encode([]rune(long))); n > 200 || !utf8.ValidString(long) {
		t.Fatalf("length=%d valid=%t", n, utf8.ValidString(long))
	}
}
func TestUpdatePreflightBeforeArchive(t *testing.T) {
	var mutations atomic.Int32
	s := service(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			mutations.Add(1)
		}
		http.Error(w, `{"code":"NOT_FOUND","detail":"No static resource revisions"}`, http.StatusNotFound)
	})
	_, err := s.Update(context.Background(), DeployRequest{Selector: Selector{ID: testutil.DeploymentID}, Source: ArchiveSource{Path: "does-not-exist"}})
	if err == nil || fault.From(err).Exit != 6 || mutations.Load() != 0 {
		t.Fatalf("preflight: %v", err)
	}
}
func TestRealArchives(t *testing.T) {
	for _, name := range []string{"app.zip"} {
		a, err := spool(context.Background(), ArchiveSource{Path: filepath.Join(testutil.Root(), "fixtures/archive", name)})
		if err != nil {
			t.Fatal(err)
		}
		path := a.file.Name()
		a.close()
		if _, err = os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("spool leaked")
		}
	}
}

func TestCreateDeploymentWorkspace(t *testing.T) {
	s := service(t, func(w http.ResponseWriter, r *http.Request) {
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request["workspaceId"] != "workspace" {
			t.Errorf("workspace = %v", request["workspaceId"])
		}
		configuration := request["configuration"].(map[string]any)
		if names, _ := json.Marshal(configuration["taskDefNames"]); string(names) != `["conductor_foundry_integration"]` {
			t.Errorf("task definition names = %s", names)
		}
		if _, ok := configuration["workerAuthentication"]; ok {
			t.Errorf("unexpected worker authentication: %v", configuration)
		}
		if _, ok := configuration["capacity"]; ok {
			t.Error("explicit capacity sent")
		}
		if _, ok := configuration["destinationName"]; ok {
			t.Error("explicit destination sent")
		}
		if _, ok := configuration["networkAccess"]; ok {
			t.Error("network configuration sent")
		}
		respond(t, w, "accepted")
	})
	if _, err := s.submitDeployment(context.Background(), DeployRequest{TaskDefNames: []string{"conductor_foundry_integration"}, Name: "demo"}, Image{ArtifactID: "artifact"}, "workspace"); err != nil {
		t.Fatal(err)
	}
}

func TestCreateDeploymentKindByWorkerAuth(t *testing.T) {
	for _, tc := range []struct {
		mode, kind, auth string
	}{
		{"", "TOOL", ""}, {"none", "TOOL", ""}, {"NoNe", "TOOL", ""},
		{"managed", "WORKER", "MANAGED"}, {"MaNaGeD", "WORKER", "MANAGED"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			s := service(t, func(w http.ResponseWriter, r *http.Request) {
				var request foundry.CreateDeploymentRequest
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Fatal(err)
				}
				if request.Kind != tc.kind || request.Configuration.WorkerAuthentication != tc.auth {
					t.Fatalf("kind=%q auth=%q, want %q %q", request.Kind, request.Configuration.WorkerAuthentication, tc.kind, tc.auth)
				}
				respond(t, w, "accepted")
			})
			_, err := s.submitDeployment(t.Context(), DeployRequest{Name: "demo", WorkerAuth: tc.mode}, Image{ArtifactID: "artifact"}, "workspace")
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCreateRequiresTaskDefNamesBeforeIO(t *testing.T) {
	s := service(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusInternalServerError)
	})
	for _, names := range [][]string{nil, {}, {""}, {"invoice", " "}} {
		_, err := s.Create(context.Background(), DeployRequest{Name: "demo", WorkerAuth: "managed", TaskDefNames: names, Source: ArchiveSource{Path: "missing.zip"}})
		if err == nil || fault.From(err).Exit != 2 || !strings.Contains(err.Error(), "--task-def-names") {
			t.Fatalf("expected missing task definition names error before IO: %v", err)
		}
	}
}

func TestCreateRequiresWorkspaceBeforeIO(t *testing.T) {
	for _, target := range []string{"", "  "} {
		t.Run("target="+target, func(t *testing.T) {
			s := service(t, func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				w.WriteHeader(http.StatusInternalServerError)
			})
			s.Connection.Target = target
			s.Connection.WorkspaceID = ""
			_, err := s.Create(context.Background(), DeployRequest{TaskDefNames: []string{"conductor_foundry_integration"}, Name: "demo", Source: ArchiveSource{Path: "does-not-exist"}})
			if err == nil || fault.From(err).Exit != 2 || !strings.Contains(err.Error(), "--target or FOUNDRY_TARGET") {
				t.Fatalf("expected missing workspace error before archive access: %v", err)
			}
		})
	}
}

func TestDeploymentScopeAndObservedSearch(t *testing.T) {
	s := service(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == foundryurl.Paths().Runs().EscapedPath() {
			_, _ = io.WriteString(w, `{"items":[]}`)
			return
		}
		if r.URL.Path == foundryurl.Paths().Workspaces().EscapedPath() {
			_, _ = io.WriteString(w, `{"items":[{"id":"workspace","name":"default"},{"id":"other","name":"second"},{"id":"empty","name":"empty"}]}`)
			return
		}
		if r.URL.Path != foundryurl.Paths().Deployments().EscapedPath() || r.URL.Query().Has(foundryurl.QueryKind) {
			t.Errorf("unexpected request: %s", r.URL)
		}
		var page foundry.Page[foundry.Deployment]
		if err := json.Unmarshal(testutil.Fixture(t, "deployments"), &page); err != nil {
			t.Fatal(err)
		}
		worker := page.Items[0]
		worker.WorkspaceID = "workspace"
		tool := worker
		tool.Kind = "TOOL"
		tool.ID = "0199a013-0001-7000-8000-000000000003"
		other := worker
		other.ID = "0199a013-0001-7000-8000-000000000002"
		other.WorkspaceID = "other"
		deleted := worker
		deleted.DesiredState = "DELETED"
		page.Items = []foundry.Deployment{worker, tool, other, deleted}
		_ = json.NewEncoder(w).Encode(page)
	})
	for _, tc := range []struct {
		target string
		want   int
		exit   int
	}{
		{"", 3, 4}, {"default", 2, 4}, {"workspace", 2, 4}, {"other", 1, 0}, {"empty", 0, 3},
	} {
		t.Run("target="+tc.target, func(t *testing.T) {
			s.Connection.Target = tc.target
			s.Connection.WorkspaceID = ""
			items, err := s.List(context.Background(), ListRequest{Status: "ready"})
			if err != nil || len(items) != tc.want {
				t.Fatalf("observed scope: %v %v", items, err)
			}
			_, err = s.Resolve(context.Background(), Selector{Name: "demo"})
			exit := 0
			if err != nil {
				exit = fault.From(err).Exit
			}
			if exit != tc.exit {
				t.Fatalf("resolve exit = %d, want %d: %v", exit, tc.exit, err)
			}
		})
	}
}
func TestStoppedSandboxSearchAndResolution(t *testing.T) {
	for _, state := range []string{"STOPPING", "STOPPED"} {
		t.Run(state, func(t *testing.T) {
			s := service(t, func(w http.ResponseWriter, _ *http.Request) {
				var page foundry.Page[foundry.Deployment]
				if err := json.Unmarshal(testutil.Fixture(t, "deployments"), &page); err != nil {
					t.Error(err)
				}
				page.Items[0].DesiredState = "STOPPED"
				page.Items[0].Observed.State = state
				_ = json.NewEncoder(w).Encode(page)
			})
			items, err := s.List(context.Background(), ListRequest{Status: strings.ToLower(state)})
			if err != nil || len(items) != 1 || items[0].State != state {
				t.Fatalf("search=%+v error=%v", items, err)
			}
			id, err := s.Resolve(context.Background(), Selector{Name: "demo"})
			if err != nil || id != testutil.DeploymentID {
				t.Fatalf("resolve=%s error=%v", id, err)
			}
		})
	}
}

func TestLatestRunAndActiveRevision(t *testing.T) {
	s := service(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case foundryurl.Paths().Deployment(testutil.DeploymentID).EscapedPath():
			var deployment foundry.Deployment
			if err := json.Unmarshal(testutil.Fixture(t, "deployment"), &deployment); err != nil {
				t.Fatal(err)
			}
			deployment.LatestRun = &foundry.RunSummary{RunID: "newer", State: "FAILED"}
			_ = json.NewEncoder(w).Encode(deployment)
		case foundryurl.Paths().Revisions(testutil.DeploymentID).EscapedPath():
			respond(t, w, "revisions")
		default:
			t.Errorf("unexpected request: %s", r.URL)
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	status, err := s.Status(context.Background(), Selector{ID: testutil.DeploymentID})
	if err != nil || status.LatestRun == nil || status.LatestRun.RunID != "newer" {
		t.Fatalf("status: %+v %v", status, err)
	}
	versions, err := s.Versions(context.Background(), Selector{ID: testutil.DeploymentID})
	if err != nil || len(versions) != 1 || !versions[0].Active || versions[0].Version != 2 || versions[0].Artifact != "0199a013-0001-7000-8000-000000000004" {
		t.Fatalf("versions: %+v %v", versions, err)
	}
}
func TestCreateNameConflictAcrossWorkspaces(t *testing.T) {
	s := service(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Query().Get(foundryurl.QueryName) != "demo" || r.URL.Query().Get(foundryurl.QueryKind) != "" {
			t.Errorf("name lookup: %s %s", r.Method, r.URL)
		}
		_, _ = io.WriteString(w, `{"items":[{"id":"existing","name":"demo","kind":"TOOL","workspaceId":"other"}]}`)
	})
	s.Connection.Target = "default"
	_, err := s.Create(context.Background(), DeployRequest{TaskDefNames: []string{"conductor_foundry_integration"}, Name: "demo", Source: ArchiveSource{Path: "missing"}})
	if err == nil || fault.From(err).Exit != 4 {
		t.Fatalf("conflict: %v", err)
	}
}

func TestGetPreservesFullRunHistory(t *testing.T) {
	s := service(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case foundryurl.Paths().Deployment(testutil.DeploymentID).EscapedPath():
			respond(t, w, "deployment")
		case foundryurl.Paths().Runs().EscapedPath():
			_, _ = io.WriteString(w, `{"items":[{"runId":"z","createdAt":"2026-10-02T00:00:00Z"},{"runId":"missing"},{"runId":"older","createdAt":"2026-10-01T00:00:00Z"},{"runId":"a","createdAt":"2026-10-02T00:00:00Z"}]}`)
		default:
			t.Errorf("unexpected request: %s", r.URL)
		}
	})
	detail, err := s.Get(context.Background(), Selector{ID: testutil.DeploymentID}, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, run := range detail.Runs {
		ids = append(ids, run.RunID)
	}
	if !slices.Equal(ids, []string{"a", "z", "older", "missing"}) {
		t.Fatalf("history: %v", ids)
	}
}

func TestStatusUsesEmbeddedRunSummary(t *testing.T) {
	for _, hasRun := range []bool{true, false} {
		t.Run(strconv.FormatBool(hasRun), func(t *testing.T) {
			var requests int
			var deployment foundry.Deployment
			if err := json.Unmarshal(testutil.Fixture(t, "deployment"), &deployment); err != nil {
				t.Fatal(err)
			}
			if !hasRun {
				deployment.LatestRun = nil
			}
			s := service(t, func(w http.ResponseWriter, r *http.Request) {
				requests++
				if r.URL.Path != foundryurl.Paths().Deployment(testutil.DeploymentID).EscapedPath() {
					t.Errorf("unexpected request: %s", r.URL)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				_ = json.NewEncoder(w).Encode(deployment)
			})
			status, err := s.Status(context.Background(), Selector{ID: testutil.DeploymentID})
			if err != nil || requests != 1 || (status.LatestRun != nil) != hasRun {
				t.Fatalf("status=%+v requests=%d err=%v", status, requests, err)
			}
			if hasRun && *status.LatestRun != *deployment.LatestRun {
				t.Fatalf("summary changed: %+v", status.LatestRun)
			}
		})
	}
}
