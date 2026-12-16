package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeploymentsPlainErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		args   []string
		prefix string
	}{
		{"login", []string{"login"}, "Error: no saved session"},
		{"login-usage", []string{"login", "--unknown"}, "Error: unknown flag"},
		{"logs", []string{"logs"}, "Error: "},
		{"list", []string{"list"}, "┌"},
		{"sso-login", []string{"sso", "login", "--unknown"}, "┌"},
		{"json", []string{"login", "--json"}, "{\n"},
		{"csv", []string{"login", "--csv"}, "ERROR,CODE,TRACE ID,HINT\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"deployments", "--foundry-url", "https://foundry.example.com/deployments", "--no-progress"}, tc.args...)
			code, out, stderr := runCLI(t, args...)
			if code == 0 || out != "" || !strings.HasPrefix(stderr, tc.prefix) {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, out, stderr)
			}
			if strings.HasPrefix(tc.prefix, "Error:") && strings.ContainsAny(stderr, "│┌\x1b\r`") {
				t.Fatalf("plain error contains formatting: %q", stderr)
			}
			if tc.name == "login" && (!strings.Contains(stderr, "https://foundry.example.com/deployments") || !strings.Contains(stderr, "conductor deployments sso login")) {
				t.Fatalf("missing URL or recovery hint: %q", stderr)
			}
			if tc.name == "json" && !json.Valid([]byte(stderr)) {
				t.Fatalf("invalid JSON: %q", stderr)
			}
		})
	}
}

func TestDeploymentsLoginOutput(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"app:key","kind":"API_KEY","tenantId":"0001"}`))
	}))
	t.Cleanup(server.Close)
	for _, tc := range []struct {
		name  string
		flags []string
		want  string
	}{
		{"plain", nil, "Logged in to " + server.URL + "\n"},
		{"json", []string{"--json"}, "\"issuer\": \"" + server.URL + "\""},
		{"csv", []string{"--csv"}, "SOURCE,ISSUER,KEY ID"},
		{"template", []string{"--format", "{{.issuer}}"}, server.URL + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"deployments", "login", "--foundry-url", server.URL, "--token", "test-api-key"}, tc.flags...)
			code, out, stderr := runCLI(t, args...)
			if code != 0 || stderr != "" || !strings.Contains(out, tc.want) {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, out, stderr)
			}
			if tc.name == "plain" && out != tc.want {
				t.Fatalf("plain output=%q, want=%q", out, tc.want)
			}
		})
	}
}

func TestDeploymentsHelp(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"--help"}, {"deployments", "--help"}, {"deployments", "create", "--help"}, {"deployments", "update", "--help"}} {
		code, out, stderr := runCLI(t, args...)
		if code != 0 || !strings.Contains(out, "deployments") {
			t.Fatalf("%v: %d %s %s", args, code, out, stderr)
		}
	}
}

func TestDeploymentsFeatures(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"create", "list-versions", "rollback", "add-tag", "delete-tag", "list-tags", "take-snapshot", "resume-snapshot", "list-snapshots"} {
		t.Run(command, func(t *testing.T) {
			code, out, stderr := runCLI(t, "deployments", command, "--help")
			if code != 0 || !strings.Contains(out, "conductor deployments "+command) {
				t.Fatalf("missing command help: %d %s %s", code, out, stderr)
			}
		})
	}
	for _, tc := range []struct{ command, option string }{
		{"get", "--version"}, {"create", "--tag"}, {"list", "--tag"},
	} {
		t.Run(tc.command+"/"+tc.option, func(t *testing.T) {
			code, out, stderr := runCLI(t, "deployments", tc.command, "--help")
			if code != 0 || !strings.Contains(out, tc.option) {
				t.Fatalf("missing option: %d %s %s", code, out, stderr)
			}
			code, out, stderr = runCLI(t, "__complete", "deployments", tc.command, tc.option)
			if code != 0 || !strings.Contains(out, tc.option) {
				t.Fatalf("missing completion: %d %s %s", code, out, stderr)
			}
		})
	}
}

func TestDeploymentsCompletion(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"__complete", ""}, {"__completeNoDesc", ""},
	} {
		command := offlineCLI(t, args...)
		var stderr bytes.Buffer
		command.Stderr = &stderr
		out, err := command.Output()
		if err != nil || !strings.Contains(string(out), "deployments") {
			t.Fatalf("%v: %v %s %s", args, err, out, &stderr)
		}
	}
}

func TestDeploymentsMissingEndpointAndLogging(t *testing.T) {
	t.Parallel()
	code, out, stderr := runCLI(t, "deployments", "list", "--json")
	if code != 2 || out != "" || !strings.Contains(stderr, "FOUNDRY_URL") {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
	for _, args := range [][]string{
		{"-v", "deployments", "config", "list", "--json", "--no-progress"},
		{"deployments", "config", "list", "-v", "--json", "--no-progress"},
	} {
		code, out, stderr = runCLI(t, args...)
		if code != 0 || !strings.Contains(stderr, "DEBUG") || !strings.Contains(out, "display.color") {
			t.Fatalf("%v: %d %s %s", args, code, out, stderr)
		}
	}
	code, _, stderr = runCLI(t, "deployments", "list", "--log=debug")
	if code != 2 || !strings.Contains(stderr, "unknown flag") {
		t.Fatalf("legacy log flag accepted: %d %s", code, stderr)
	}
}

func TestDeploymentsConfigProfiles(t *testing.T) {
	t.Parallel()
	for _, profile := range []string{"", "default", "team"} {
		t.Run(profile, func(t *testing.T) {
			args := []string{"--profile", profile, "deployments", "config", "set", "display.color", "never"}
			command := offlineCLI(t, args...)
			directory := filepath.Join(command.Dir, ".conductor-cli")
			if err := os.Mkdir(directory, 0700); err != nil {
				t.Fatal(err)
			}
			name := "config.yaml"
			if profile == "team" {
				name = "config-team.yaml"
			}
			path := filepath.Join(directory, name)
			original := "# keep comment\nserver: https://conductor.example/api\nauth-token: secret\n"
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			if out, err := command.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			contents, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"# keep comment", "server: https://conductor.example/api", "auth-token: secret", "foundry:", "color: \"never\""} {
				if !strings.Contains(string(contents), want) {
					t.Fatalf("missing %q in %s", want, contents)
				}
			}
		})
	}
}

func TestDeploymentsManuals(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	command := offlineCLI(t, "man", "--output", directory)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, name := range []string{"conductor-deployments", "conductor-deployments-create", "conductor-deployments-update", "conductor-deployments-list-tags", "conductor-deployments-list-snapshots"} {
		data, err := os.ReadFile(filepath.Join(directory, "man1", name+".1"))
		if err != nil || !strings.Contains(strings.ToLower(string(data)), "experimental") {
			t.Fatalf("%s: %v %s", name, err, data)
		}
	}
}

func TestConductorConfigSavePreservesFoundry(t *testing.T) {
	t.Parallel()
	command := cliCommand(t, "config", "save")
	directory := filepath.Join(command.Dir, ".conductor-cli")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "config.yaml")
	initial := "server: http://localhost:8080/api\nfoundry:\n  display:\n    color: never\n"
	if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	command.Stdin = strings.NewReader("\n\n")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	contents, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(contents), "foundry:") || !strings.Contains(string(contents), "color: never") {
		t.Fatalf("lost Foundry settings: %v %s", err, contents)
	}
}
