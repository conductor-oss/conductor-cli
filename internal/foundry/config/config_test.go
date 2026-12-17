package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/cliconfig"
	"gopkg.in/yaml.v3"
)

func TestConductorPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dirs := DefaultDirectories()
	want := filepath.Join(home, cliconfig.DirName, "config.yaml")
	paths, err := dirs.Paths("")
	if err != nil || len(paths) != 1 || paths[0] != want {
		t.Fatalf("paths=%v err=%v", paths, err)
	}
	if state, err := dirs.StateDir(); err != nil || state != filepath.Join(home, cliconfig.DirName, "foundry") {
		t.Fatalf("state=%q err=%v", state, err)
	}
	dirs.Profile = "missing"
	if _, err := dirs.Paths(""); err == nil {
		t.Fatal("missing named profile accepted")
	}
	if _, err := dirs.Paths(filepath.Join(home, "config.toml")); err == nil {
		t.Fatal("non-YAML path accepted")
	}
}

func TestConnectionRequiresExplicitEndpoint(t *testing.T) {
	if _, err := ResolveConnection(Overrides{}, nil); err == nil {
		t.Fatal("implicit endpoint accepted")
	}
	endpoint := "https://foundry.example.com"
	result, err := ResolveConnection(Overrides{}, map[string]string{"FOUNDRY_URL": endpoint, "FOUNDRY_TOKEN": "key"})
	if err != nil || result.FoundryURL != endpoint || result.Auth.Token != "key" {
		t.Fatalf("%+v %v", result, err)
	}
	blank := ""
	if _, err := ResolveConnection(Overrides{FoundryURL: &blank}, map[string]string{"FOUNDRY_URL": endpoint}); err == nil {
		t.Fatal("blank explicit endpoint fell back to environment")
	}
}

func TestYAMLSettingsPreserveConductor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	original := "# connection\nserver: https://conductor.example/api\nauth-token: secret\nfoundry:\n  display:\n    color: auto # preference\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	color, ascii := "never", "true"
	if err := WriteSetting(path, "display.color", &color); err != nil {
		t.Fatal(err)
	}
	if err := WriteSetting(path, "display.ascii", &ascii); err != nil {
		t.Fatal(err)
	}
	display, err := Load([]string{path})
	if err != nil || display.Color != "never" || display.ASCII == nil || !*display.ASCII {
		t.Fatalf("%+v %v", display, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err = yaml.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	if document["server"] != "https://conductor.example/api" || document["auth-token"] != "secret" || !strings.Contains(string(data), "# connection") {
		t.Fatalf("connection lost: %s", data)
	}
}

func TestYAMLSettingUnset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("foundry:\n  display:\n    color: never\n    ascii: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := WriteSetting(path, "display.color", nil); err != nil {
		t.Fatal(err)
	}
	display, err := Load([]string{path})
	if err != nil || display.Color != "" || display.ASCII == nil || !*display.ASCII {
		t.Fatalf("unset changed other settings: %+v %v", display, err)
	}
}

func TestInvalidYAMLDoesNotExposeCredentials(t *testing.T) {
	for _, data := range []string{"foundry: [secret", "foundry:\n  display:\n    ascii: secret\n", "foundry:\n  display:\n    color: secret\n"} {
		_, err := Parse("config.yaml", []byte(data))
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unsafe config error: %v", err)
		}
	}
}

func TestYAMLWriterRespectsLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path+".lock", nil, 0600); err != nil {
		t.Fatal(err)
	}
	value := "never"
	if err := WriteSetting(path, "display.color", &value); err == nil {
		t.Fatal("ignored writer lock")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("wrote locked configuration")
	}
}
