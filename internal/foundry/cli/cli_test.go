package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func invoke(t *testing.T, server string, args []string, input string) (int, string, string) {
	t.Helper()
	var out, err bytes.Buffer
	code := Run(context.Background(), args, Streams{In: strings.NewReader(input), Out: &out, Err: &err}, map[string]string{"FOUNDRY_CONFIG": testutil.Config(t, ""), "FOUNDRY_URL": server, "FOUNDRY_WORKSPACE_ID": "workspace"})
	return code, out.String(), err.String()
}

func TestUnknownCommandSuggestionFormatting(t *testing.T) {
	for _, tty := range []bool{false, true} {
		var out, stderr bytes.Buffer
		code := Run(context.Background(), []string{"stopp"}, Streams{Out: &out, Err: &stderr, OutTTY: tty, ErrTTY: tty}, map[string]string{"NO_COLOR": "1"})
		if code != 2 || out.Len() != 0 {
			t.Fatalf("TTY=%t: exit=%d stdout=%q stderr=%q", tty, code, out.String(), stderr.String())
		}
		output := testutil.TableText(t, stderr.String())
		for _, want := range []string{`unknown command "stopp" for "deployments"`, "Did you mean this?", "stop", "Run deployments --help for usage."} {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %q: %s", want, output)
			}
		}
	}
}

func TestDurationSettings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, variable, value string
		args                  []string
		want                  int
	}{
		{"request environment needs unit", "FOUNDRY_REQUEST_TIMEOUT", "5", []string{"list"}, 2},
		{"connect environment needs unit", "FOUNDRY_CONNECT_TIMEOUT", "5", []string{"list"}, 2},
		{"upload environment needs unit", "FOUNDRY_UPLOAD_IDLE_TIMEOUT", "5", []string{"list"}, 2},
		{"run environment needs unit", "FOUNDRY_RUN_TIMEOUT", "5", []string{"start", "--name", "demo"}, 2},
		{"request flag overrides environment", "FOUNDRY_REQUEST_TIMEOUT", "5", []string{"--request-timeout", "2m", "list"}, 0},
		{"run flag overrides environment", "FOUNDRY_RUN_TIMEOUT", "5", []string{"start", "--name", "demo", "--run-timeout", "2m"}, 0},
		{"negative timeout rejected", "FOUNDRY_CONNECT_TIMEOUT", "-1s", []string{"list"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := testutil.NewServer(t)
			var out, stderr bytes.Buffer
			env := map[string]string{"FOUNDRY_CONFIG": testutil.Config(t, ""), "FOUNDRY_URL": server.URL, tc.variable: tc.value}
			code := Run(context.Background(), tc.args, Streams{In: strings.NewReader(""), Out: &out, Err: &stderr}, env)
			if code != tc.want {
				t.Fatalf("exit %d, want %d: %s", code, tc.want, stderr.String())
			}
		})
	}
}

func TestRetryFlag(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, variable string
		args           []string
		want           int32
	}{
		{"default", "", []string{"list"}, 3},
		{"disabled", "", []string{"--retry", "0", "list"}, 1},
		{"four", "", []string{"--retry", "4", "list"}, 5},
		{"environment", "1", []string{"list"}, 2},
		{"flag overrides environment", "4", []string{"--retry", "0", "list"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				w.WriteHeader(http.StatusBadGateway)
			}))
			defer server.Close()
			env := map[string]string{"FOUNDRY_CONFIG": testutil.Config(t, ""), "FOUNDRY_URL": server.URL}
			if tc.variable != "" {
				env["FOUNDRY_RETRY"] = tc.variable
			}
			var out, stderr bytes.Buffer
			code := Run(context.Background(), tc.args, Streams{In: strings.NewReader(""), Out: &out, Err: &stderr}, env)
			if code == 0 || calls.Load() != tc.want {
				t.Fatalf("exit=%d, attempts=%d, want=%d", code, calls.Load(), tc.want)
			}
		})
	}
	server := testutil.NewServer(t)
	for _, tc := range []struct{ variable, flag string }{{"", "-1"}, {"", "invalid"}, {"-1", ""}, {"invalid", ""}} {
		env := map[string]string{"FOUNDRY_CONFIG": testutil.Config(t, ""), "FOUNDRY_URL": server.URL}
		args := []string{"list"}
		if tc.flag != "" {
			args = append([]string{"--retry", tc.flag}, args...)
		} else {
			env["FOUNDRY_RETRY"] = tc.variable
		}
		var out, stderr bytes.Buffer
		if code := Run(context.Background(), args, Streams{In: strings.NewReader(""), Out: &out, Err: &stderr}, env); code != 2 {
			t.Errorf("flag=%q env=%q: exit=%d, want=2", tc.flag, tc.variable, code)
		}
	}
}

func TestEveryCommand(t *testing.T) {
	t.Parallel()
	archive := filepath.Join(testutil.Root(), "fixtures/archive/app.zip")
	jar := filepath.Join(testutil.Root(), "fixtures/archive/app.jar")
	cases := [][]string{
		{"list"}, {"get", "--name", "demo"}, {"status", "--name", "demo"},
		{"list", "--name", "dem*", "--status", "READY"},
		{"create", "--task-def-names", "conductor_foundry_integration", "--name", "new-demo", "--archive", archive, "--target", "default", "--wait"},
		{"create", "--task-def-names", "conductor_foundry_integration", "--name", "jar-demo", "--archive", jar, "--target", "default"},
		{"update", "--name", "demo", "--archive", archive, "--wait"},
		{"delete", "--name", "demo", "--yes", "--wait"},
		{"start", "--name", "demo", "--wait"}, {"stop", "--name", "demo"},
		{"scale", "--name", "demo", "--replicas", "2"},
		{"take-snapshot", "--name", "demo", "--snapshot-name", "before", "--wait"},
		{"resume-snapshot", "--name", "demo", "--snapshot-name", "before", "--wait"},
		{"list-snapshots", "--name", "demo"}, {"list-versions", "--name", "demo"},
		{"rollback", "--name", "demo", "--version", "1"},
		{"get", "--name", "demo", "--version", "2"},
		{"add-tag", "--name", "demo", "team=sdk"}, {"delete-tag", "--name", "demo", "owner"},
		{"list-tags", "--name", "demo"}, {"list", "--tag", "team=sdk"},
		{"create", "--task-def-names", "conductor_foundry_integration", "--name", "new-demo", "--archive", archive, "--target", "default", "--tag", "team=sdk"},
		{"artifact", "upload", "--archive", archive},
		{"artifact", "upload", "--archive", jar},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			server := testutil.NewServer(t)
			code, out, err := invoke(t, server.URL, append([]string{"--json"}, args...), "")
			want := 0
			if strings.Contains(strings.Join(args, " "), "--tag") || slices.Contains([]string{"update", "take-snapshot", "resume-snapshot", "list-snapshots", "rollback", "add-tag", "delete-tag", "list-tags"}, args[0]) {
				want = 6
			}
			if slices.Contains(args, jar) {
				want = 2
			}
			if code != want {
				t.Fatalf("exit %d, want %d: %s", code, want, err)
			}
			if want != 0 {
				return
			}
			if !json.Valid([]byte(out)) {
				t.Fatalf("invalid JSON: %s", out)
			}
		})
	}
}

func TestDirectoryResolvesArchivePaths(t *testing.T) {
	server := testutil.NewServer(t)
	project := filepath.Join(testutil.Root(), "fixtures", "archive")
	absoluteArchive := filepath.Join(project, "app.zip")
	other := t.TempDir()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	relativeProject, err := filepath.Rel(cwd, project)
	if err != nil {
		t.Fatal(err)
	}
	// ".." from a symlinked directory resolves physically, as it would after cd.
	target := t.TempDir()
	if err = os.Mkdir(filepath.Join(target, "project"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(absoluteArchive, filepath.Join(target, "app.zip")); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(other, "link")
	if err = os.Symlink(filepath.Join(target, "project"), link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, directory, archive string
	}{
		{"absolute directory", project, "app.zip"},
		{"relative directory", relativeProject, "app.zip"},
		{"absolute archive", other, absoluteArchive},
		{"symlinked directory", link, filepath.Join("..", "app.zip")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(cwd)
			code, out, stderr := invoke(t, server.URL, []string{"artifact", "upload", "--directory", tc.directory, "--archive", tc.archive, "--json"}, "")
			if code != 0 || !json.Valid([]byte(out)) {
				t.Fatalf("exit %d, output %s, stderr %s", code, out, stderr)
			}
		})
	}
	for _, directory := range []string{filepath.Join(other, "missing"), absoluteArchive} {
		t.Chdir(cwd)
		code, _, stderr := invoke(t, server.URL, []string{"-C", directory, "list"}, "")
		if code != 2 || !strings.Contains(stderr, "--directory") {
			t.Fatalf("directory %q: exit %d, stderr %s", directory, code, stderr)
		}
	}
}

func TestDirectoryAppliesToRelativeConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	server := testutil.NewServer(t)
	dir := t.TempDir()
	data := []byte("foundry:\n  display:\n    color: 'never'\n    ascii: true\n")
	if err := os.WriteFile(filepath.Join(dir, "foundry.yaml"), data, 0600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	code := Run(context.Background(), []string{"-C", dir, "list", "--json"}, Streams{In: strings.NewReader(""), Out: &out, Err: &stderr}, map[string]string{"FOUNDRY_CONFIG": "foundry.yaml", "FOUNDRY_URL": server.URL})
	if code != 0 || !json.Valid(out.Bytes()) {
		t.Fatalf("exit %d, output %s, stderr %s", code, out.String(), stderr.String())
	}
}

func TestSettingsPrecedence(t *testing.T) {
	server := testutil.NewServer(t)
	configPath := testutil.Config(t, "foundry:\n  display:\n    color: 'never'\n    ascii: true\n    timezone: 'utc'\n")
	for _, tc := range []struct {
		name            string
		args            []string
		env             map[string]string
		color, timezone string
		ascii           bool
	}{
		{"config", nil, nil, "never", "utc", true},
		{"env", nil, map[string]string{"FOUNDRY_COLOR": "always", "FOUNDRY_ASCII": "false", "FOUNDRY_TIMEZONE": "local"}, "always", "local", false},
		{"flag", []string{"--color", "auto", "--ascii", "--timezone", "utc"}, map[string]string{"FOUNDRY_COLOR": "always", "FOUNDRY_ASCII": "false", "FOUNDRY_TIMEZONE": "local"}, "auto", "utc", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &app{env: map[string]string{"FOUNDRY_CONFIG": configPath, "FOUNDRY_URL": server.URL}}
			maps.Copy(a.env, tc.env)
			root := a.command()
			root.SetArgs(append(tc.args, "list"))
			root.SetOut(io.Discard)
			root.SetErr(io.Discard)
			a.streams = Streams{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard}
			if err := root.ExecuteContext(context.Background()); err != nil {
				t.Fatal(err)
			}
			if a.output.Color != tc.color || a.mode.ASCII != tc.ascii || a.output.Timezone != tc.timezone {
				t.Fatalf("settings: %#v, want color=%q timezone=%q ascii=%t", a.output, tc.color, tc.timezone, tc.ascii)
			}
		})
	}
}

func TestConnectionFlagsOverrideEnvironment(t *testing.T) {
	server := testutil.NewServer(t)
	var out, stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"--foundry-url", server.URL, "--target", "default", "--workspace-id", "workspace", "list", "--json",
	}, Streams{In: strings.NewReader(""), Out: &out, Err: &stderr}, map[string]string{
		"FOUNDRY_CONFIG": testutil.Config(t, ""),
		"FOUNDRY_URL":    urlutil.Origin(urlutil.HTTP, testurl.UnreachableHost).String(), "FOUNDRY_TARGET": "env-target", "FOUNDRY_WORKSPACE_ID": "env-workspace",
	})
	if code != 0 || !json.Valid(out.Bytes()) {
		t.Fatalf("flags did not override environment: exit %d, output %s, stderr %s", code, out.String(), stderr.String())
	}
}

func TestOptionalConfigIsReadOnly(t *testing.T) {
	server := testutil.NewServer(t)
	configHome := t.TempDir()
	dirs := config.Directories{ConfigHome: configHome, StateHome: t.TempDir()}
	var out, stderr bytes.Buffer
	code := run(context.Background(), []string{"--foundry-url", server.URL, "list", "--json"},
		Streams{In: strings.NewReader(""), Out: &out, Err: &stderr}, nil, dirs)
	if code != 0 || !json.Valid(out.Bytes()) {
		t.Fatalf("missing optional config: exit %d, output %s, stderr %s", code, out.String(), stderr.String())
	}
	for _, base := range []string{dirs.ConfigHome, dirs.StateHome} {
		if _, err := os.Stat(filepath.Join(base, "foundry")); !os.IsNotExist(err) {
			t.Fatalf("CLI created a directory under %s: %v", base, err)
		}
	}
}
func TestValidationBeforeNetwork(t *testing.T) {
	server := testutil.NewServer(t)
	cases := [][]string{
		{"create"},
		{"get", "-identifier", "demo"}, {"delete", "--name", "demo"},
		{"get", "--name", "demo", "--format", "{{"}, {"list", "--csv", "--json"},
		{"create", "--task-def-names", "conductor_foundry_integration", "--name", "-", "--archive", "-"}, {"list", "--color", "bad"}, {"list", "--timezone", "bad"},
		{"list", "--ascii=invalid"}, {"get", "--name", ""},
		{"start", "--name", "demo", "--run-timeout", "0s"}, {"scale", "--name", "demo", "--replicas", "-1"},
		{"scale", "--name", "demo", "--replicas", "0"},
		{"scale", "--name", "demo", "--replicas", "2147483648"},
		{"scale", "--name", "demo"},
		{"create", "--task-def-names", "conductor_foundry_integration", "--name", "demo", "--archive", "missing.zip", "--worker-auth", "invalid"},
		{"create", "--task-def-names", "conductor_foundry_integration", "--name", "demo", "--archive", "missing.zip", "--worker-auth", ""},
		{"--tui"}, {"list", "--status", "INVALID"},
		{"rollback", "--name", "demo", "--version", "0"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			code, _, err := invoke(t, server.URL, args, "")
			if code != 2 {
				t.Fatalf("exit %d: %s", code, err)
			}
		})
	}
	if len(server.Log()) != 0 {
		t.Fatalf("validation sent requests: %v", server.Log())
	}
}
func TestDeployRequiresTaskDefNamesBeforeIO(t *testing.T) {
	server := testutil.NewServer(t)
	for _, flags := range [][]string{
		nil,
		{"--task-def-names="},
		{"--task-def-names", " "},
		{"--task-def-names", ","},
		{"--task-def-names", "invoice,"},
		{"--task-def-names", "invoice", "--task-def-names", " "},
	} {
		t.Run(strings.Join(flags, " "), func(t *testing.T) {
			args := append([]string{"create", "--name", "demo", "--archive", "missing.zip", "--worker-auth", "managed"}, flags...)
			code, _, stderr := invoke(t, server.URL, args, "")
			if code != 2 || !strings.Contains(stderr, "task-def-names") {
				t.Fatalf("exit=%d stderr=%s", code, stderr)
			}
		})
	}
	if len(server.Log()) != 0 {
		t.Fatalf("validation sent requests: %v", server.Log())
	}
}

func TestDeployTaskDefNamesByWorkerAuth(t *testing.T) {
	archive := filepath.Join(testutil.Root(), "fixtures/archive/app.zip")
	for _, tc := range []struct {
		name  string
		flags []string
		want  int
	}{
		{"default none without names", nil, 0},
		{"explicit none without names", []string{"--worker-auth", "none"}, 0},
		{"mixed case none without names", []string{"--worker-auth", "NoNe"}, 0},
		{"managed without names", []string{"--worker-auth", "managed"}, 2},
		{"upper case managed without names", []string{"--worker-auth", "MANAGED"}, 2},
		{"managed with names", []string{"--worker-auth", "managed", "--task-def-names", "invoice"}, 0},
		{"none with names", []string{"--worker-auth", "none", "--task-def-names", "invoice"}, 0},
		{"none with empty names", []string{"--worker-auth", "none", "--task-def-names="}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := testutil.NewServer(t)
			args := append([]string{"create", "--name", "new-demo", "--archive", archive, "--target", "default"}, tc.flags...)
			code, _, stderr := invoke(t, server.URL, args, "")
			if code != tc.want {
				t.Fatalf("exit=%d, want=%d: %s", code, tc.want, stderr)
			}
			if tc.want == 2 {
				if !strings.Contains(stderr, "task-def-names") {
					t.Fatalf("missing task-def-names error: %s", stderr)
				}
				if len(server.Log()) != 0 {
					t.Fatalf("validation sent requests: %v", server.Log())
				}
			}
		})
	}
}

func TestIngressFlags(t *testing.T) {
	archive := filepath.Join(testutil.Root(), "fixtures/archive/app.zip")
	for _, tc := range []struct {
		name  string
		flags []string
		want  string
		code  int
	}{
		{"omitted", nil, "null", 0},
		{"enabled", []string{"--ingress"}, `{"enabled":true,"port":8080}`, 0},
		{"custom port", []string{"--ingress", "--ingress-port", "9000"}, `{"enabled":true,"port":9000}`, 0},
		{"disabled", []string{"--ingress=false"}, `{"enabled":false}`, 0},
		{"port without opt in", []string{"--ingress-port", "9000"}, "", 2},
		{"disabled port", []string{"--ingress=false", "--ingress-port", "9000"}, "", 2},
		{"zero port", []string{"--ingress", "--ingress-port", "0"}, "", 2},
		{"large port", []string{"--ingress", "--ingress-port", "65536"}, "", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := testutil.NewServer(t)
			var captured atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/deployments") {
					body, err := io.ReadAll(r.Body)
					if err != nil {
						t.Error(err)
						return
					}
					r.Body = io.NopCloser(bytes.NewReader(body))
					var payload struct {
						Configuration map[string]json.RawMessage `json:"configuration"`
					}
					if err := json.Unmarshal(body, &payload); err != nil {
						t.Error(err)
						return
					}
					value := payload.Configuration["ingress"]
					if len(value) == 0 {
						value = json.RawMessage("null")
					}
					if string(value) != tc.want {
						t.Errorf("ingress = %s, want %s", value, tc.want)
					}
					captured.Store(true)
				}
				fixture.Config.Handler.ServeHTTP(w, r)
			}))
			defer server.Close()
			args := append([]string{"create", "--name", "new-demo", "--archive", archive, "--target", "default"}, tc.flags...)
			code, _, stderr := invoke(t, server.URL, args, "")
			if code != tc.code {
				t.Fatalf("exit=%d: %s", code, stderr)
			}
			if tc.code == 0 && !captured.Load() {
				t.Fatal("deployment request missing")
			}
			if tc.code != 0 && len(fixture.Log()) != 0 {
				t.Fatal("invalid ingress sent requests")
			}
		})
	}
}

func TestSandboxCommandRemoved(t *testing.T) {
	for _, args := range [][]string{{"sandbox"}, {"sandbox", "list"}, {"sandbox", "--help"}} {
		code, _, stderr := invoke(t, "", args, "")
		if code != 2 || !strings.Contains(stderr, `unknown command "sandbox"`) {
			t.Fatalf("%v: exit=%d stderr=%s", args, code, stderr)
		}
	}
	code, out, stderr := invoke(t, "", []string{"__complete", ""}, "")
	if code != 0 {
		t.Fatalf("completion: exit=%d stderr=%s", code, stderr)
	}
	completed := make(map[string]bool)
	for line := range strings.SplitSeq(out, "\n") {
		name, _, _ := strings.Cut(line, "\t")
		completed[name] = true
	}
	if completed["sandbox"] || completed["deploy"] {
		t.Fatalf("completion exposed removed command: %s", out)
	}
	for _, name := range []string{"create", "update", "get", "list", "delete", "start", "stop", "scale", "status", "artifact", "runs", "list-versions", "rollback", "list-tags", "add-tag", "delete-tag", "list-snapshots", "take-snapshot", "resume-snapshot"} {
		if !completed[name] {
			t.Errorf("completion omitted %s: %s", name, out)
		}
	}
}

func TestOperationHelp(t *testing.T) {
	for _, spec := range commands {
		t.Run(spec.name, func(t *testing.T) {
			args := []string{spec.name, "--help"}
			if spec.name == "upload" {
				args = append([]string{"artifact"}, args...)
			}
			code, out, stderr := invoke(t, "", args, "")
			if code != 0 || !strings.Contains(out, "deployments "+strings.Join(args[:len(args)-1], " ")+" ") {
				t.Fatalf("missing help: %d %s %s", code, out, stderr)
			}
		})
	}
}

func TestOperationDiscovery(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"__complete", ""}, {"__completeNoDesc", ""}} {
		code, out, stderr := invoke(t, "", args, "")
		if code != 0 {
			t.Fatalf("%v: %d %s", args, code, stderr)
		}
		for _, name := range []string{"list-versions", "rollback", "add-tag", "delete-tag", "list-tags", "take-snapshot", "resume-snapshot", "list-snapshots"} {
			if !strings.Contains(out, name) {
				t.Errorf("%v omitted %s: %s", args, name, out)
			}
		}
	}
	for _, tc := range []struct{ command, option string }{
		{"get", "version"}, {"list", "tag"}, {"create", "tag"},
	} {
		for _, args := range [][]string{
			{tc.command, "--help"},
			{"__complete", tc.command, "--" + tc.option},
		} {
			code, out, stderr := invoke(t, "", args, "")
			if code != 0 || !strings.Contains(out, "--"+tc.option) {
				t.Fatalf("%v: %d %s %s", args, code, out, stderr)
			}
		}
	}
}

func TestBatchAndTagStdin(t *testing.T) {
	server := testutil.NewServer(t)
	code, out, err := invoke(t, server.URL, []string{"get", "--name", "-", "--json"}, "demo\nmissing\n\ndemo\n")
	if code != 3 {
		t.Fatalf("exit %d: %s", code, err)
	}
	var values []any
	if e := json.Unmarshal([]byte(out), &values); e != nil || len(values) != 2 {
		t.Fatalf("batch: %s", out)
	}
	listings := 0
	for _, request := range server.Log() {
		if strings.HasPrefix(request, "GET "+foundryurl.Paths().Deployments().EscapedPath()+"?") {
			listings++
		}
	}
	if listings != 2 {
		t.Fatalf("listings=%d", listings)
	}
	code, out, err = invoke(t, server.URL, []string{"add-tag", "--name", "demo", "-", "--json"}, "team=sdk\nowner=dev\n")
	if code != 6 || out != "" {
		t.Fatalf("tags: %d %s %s", code, out, err)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, syscall.EPIPE }
func TestBrokenPipe(t *testing.T) {
	server := testutil.NewServer(t)
	for _, args := range [][]string{{"--help"}, {"list", "--json"}, {"workspace", "list", "--json"}} {
		var err bytes.Buffer
		code := Run(context.Background(), args, Streams{In: strings.NewReader(""), Out: brokenWriter{}, Err: &err}, map[string]string{"FOUNDRY_CONFIG": testutil.Config(t, ""), "FOUNDRY_URL": server.URL, "FOUNDRY_WORKSPACE_ID": "workspace"})
		if code != 0 || err.Len() != 0 {
			t.Fatalf("broken pipe: %d %s", code, err.String())
		}
	}
}
func TestCancelBlockedStdin(t *testing.T) {
	r, w := io.Pipe()
	defer func() { _ = r.Close(); _ = w.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := readLines(ctx, r)
	if err == nil || time.Since(start) > time.Second {
		t.Fatalf("cancellation: %v", err)
	}
}
