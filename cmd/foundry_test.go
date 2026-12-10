package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFoundryHelp(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"--help"}, {"foundry", "--help"}, {"foundry", "update", "--help"}} {
		code, out, stderr := runCLI(t, args...)
		if code != 0 || !strings.Contains(out, "foundry") {
			t.Fatalf("%v: %d %s %s", args, code, out, stderr)
		}
	}
}

func TestFoundryFeatures(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"list-versions", "rollback", "add-tag", "delete-tag", "list-tags", "take-snapshot", "resume-snapshot", "list-snapshots"} {
		t.Run(command, func(t *testing.T) {
			code, out, stderr := runCLI(t, "foundry", command, "--help")
			if code != 0 || !strings.Contains(out, "conductor foundry "+command) {
				t.Fatalf("missing command help: %d %s %s", code, out, stderr)
			}
		})
	}
	for _, tc := range []struct{ command, option string }{
		{"get", "--version"}, {"deploy", "--tag"}, {"list", "--tag"},
	} {
		t.Run(tc.command+"/"+tc.option, func(t *testing.T) {
			code, out, stderr := runCLI(t, "foundry", tc.command, "--help")
			if code != 0 || !strings.Contains(out, tc.option) {
				t.Fatalf("missing option: %d %s %s", code, out, stderr)
			}
			code, out, stderr = runCLI(t, "__complete", "foundry", tc.command, tc.option)
			if code != 0 || !strings.Contains(out, tc.option) {
				t.Fatalf("missing completion: %d %s %s", code, out, stderr)
			}
		})
	}
}

func TestFoundryCompletion(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"__complete", ""}, {"__completeNoDesc", ""},
	} {
		command := offlineCLI(t, args...)
		var stderr bytes.Buffer
		command.Stderr = &stderr
		out, err := command.Output()
		if err != nil || !strings.Contains(string(out), "foundry") {
			t.Fatalf("%v: %v %s %s", args, err, out, &stderr)
		}
	}
}

func TestFoundryMissingEndpointAndLogging(t *testing.T) {
	t.Parallel()
	code, out, stderr := runCLI(t, "foundry", "list", "--json")
	if code != 2 || out != "" || !strings.Contains(stderr, "FOUNDRY_URL") {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
	for _, args := range [][]string{
		{"-v", "foundry", "config", "list", "--json", "--no-progress"},
		{"foundry", "config", "list", "-v", "--json", "--no-progress"},
	} {
		code, out, stderr = runCLI(t, args...)
		if code != 0 || !strings.Contains(stderr, "DEBUG") || !strings.Contains(out, "display.color") {
			t.Fatalf("%v: %d %s %s", args, code, out, stderr)
		}
	}
	code, _, stderr = runCLI(t, "foundry", "list", "--log=debug")
	if code != 2 || !strings.Contains(stderr, "unknown flag") {
		t.Fatalf("legacy log flag accepted: %d %s", code, stderr)
	}
}

func TestFoundryConfigProfiles(t *testing.T) {
	t.Parallel()
	for _, profile := range []string{"", "default", "team"} {
		t.Run(profile, func(t *testing.T) {
			args := []string{"--profile", profile, "foundry", "config", "set", "display.color", "never"}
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

func TestFoundryManuals(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	command := offlineCLI(t, "man", "--output", directory)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, name := range []string{"conductor-foundry", "conductor-foundry-update", "conductor-foundry-list-tags", "conductor-foundry-list-snapshots"} {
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
