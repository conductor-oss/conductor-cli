package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func installedManCLI(t *testing.T, npm bool) (*exec.Cmd, string, string) {
	t.Helper()
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("automatic manual installation requires Linux or macOS")
	}
	command := offlineCLI(t, "man")
	prefix := filepath.Join(t.TempDir(), "prefix with spaces")
	bin := filepath.Join(prefix, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	target := command.Path
	var packageDir string
	if npm {
		packageDir = filepath.Join(prefix, "lib", "node_modules", "@conductor-oss", "conductor-cli")
		native := filepath.Join(packageDir, "bin", "conductor")
		if err := os.MkdirAll(filepath.Dir(native), 0o700); err != nil {
			t.Fatal(err)
		}
		// A hard link preserves instrumentation while giving os.Executable the npm layout.
		if err := os.Link(command.Path, native); err != nil {
			data, readErr := os.ReadFile(command.Path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if err := os.WriteFile(native, data, 0o700); err != nil { //nolint:gosec // Test executable.
				t.Fatal(err)
			}
		}
		command.Path = native
		target = filepath.Join(packageDir, "cli.js")
		if err := os.WriteFile(target, []byte("#!/usr/bin/env node\n"), 0o700); err != nil { //nolint:gosec // Test launcher.
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(packageDir, "package.json"), []byte(`{"name":"@conductor-oss/conductor-cli","bin":{"conductor":"cli.js"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(target, filepath.Join(bin, "conductor")); err != nil {
		t.Fatal(err)
	}
	command.Env = append(command.Env, "PATH="+bin)
	return command, prefix, packageDir
}

func TestManInstallPrefix(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"binary", "npm", "override"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			command, prefix, _ := installedManCLI(t, mode == "npm")
			directory := filepath.Join(prefix, "share", "man")
			if mode == "override" {
				directory = filepath.Join(t.TempDir(), "manuals")
				command.Args = append(command.Args, "--output", directory)
				command.Env = append(command.Env, "PATH="+t.TempDir())
			}
			// Legacy XDG selection must not override the installation prefix.
			xdg := t.TempDir()
			command.Env = append(command.Env, "XDG_DATA_HOME="+xdg, "CONDUCTOR_AUTH_TOKEN=invalid-token")
			out, err := command.CombinedOutput()
			want := "Installed man pages in " + directory + "\n"
			if mode == "override" {
				want = ""
			}
			if err != nil || string(out) != want {
				t.Fatalf("install: %v output=%s; want %s", err, out, want)
			}
			checkManualContent(t, readManuals(t, directory))
			if _, err := os.Stat(filepath.Join(xdg, "man")); !os.IsNotExist(err) {
				t.Fatalf("unexpected XDG installation: %v", err)
			}
		})
	}
}

func TestManRequiresOutput(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"absent", "other-binary", "ambiguous"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			command := offlineCLI(t, "man")
			directory := t.TempDir()
			switch mode {
			case "other-binary":
				directory = filepath.Join(directory, "bin")
				if err := os.Mkdir(directory, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(directory, "conductor"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil { //nolint:gosec // Test executable.
					t.Fatal(err)
				}
			case "ambiguous":
				if err := os.Symlink(command.Path, filepath.Join(directory, "conductor")); err != nil {
					t.Fatal(err)
				}
			}
			command.Env = append(command.Env, "PATH="+directory)
			out, err := command.CombinedOutput()
			if err == nil || !bytes.Contains(out, []byte("Specify --output DIRECTORY to install manual pages")) {
				t.Fatalf("expected output requirement: %v: %s", err, out)
			}
			entries, err := os.ReadDir(command.Dir)
			if err != nil || len(entries) != 0 {
				t.Fatalf("unexpected installation: %v: %v", entries, err)
			}
		})
	}
}

func npmManualLinks(t *testing.T, prefix, packageDir string) map[string]string {
	t.Helper()
	bundled := filepath.Join(packageDir, "man")
	command := offlineCLI(t, "man", "--output", bundled)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("bundle: %v: %s", err, out)
	}
	pages := readManuals(t, bundled)
	for name := range pages {
		destination := filepath.Join(prefix, "share", "man", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(bundled, filepath.FromSlash(name)), destination); err != nil {
			t.Fatal(err)
		}
	}
	return pages
}

func TestManNpmManaged(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"managed", "partial", "override", "foreign"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			command, prefix, packageDir := installedManCLI(t, true)
			pages := npmManualLinks(t, prefix, packageDir)
			directory := prepareNpmManualCase(t, mode, command, prefix)
			want := "Installed man pages in " + directory + "\n"
			if mode == "managed" {
				want = "Manual pages are managed by npm.\n"
			}
			if mode == "override" {
				want = ""
			}
			out, err := command.CombinedOutput()
			if err != nil || string(out) != want {
				t.Fatalf("install: %v: %s; want %s", err, out, want)
			}
			checkManualContent(t, readManuals(t, directory))
			// Repairing partial or foreign links must not modify their package targets.
			for name, body := range readManuals(t, filepath.Join(packageDir, "man")) {
				if body != pages[name] {
					t.Errorf("modified bundled page %s", name)
				}
			}
			info, err := os.Lstat(filepath.Join(directory, "man1", "conductor.1"))
			if err != nil {
				t.Fatal(err)
			}
			if (info.Mode()&os.ModeSymlink != 0) != (mode == "managed") {
				t.Fatal("unexpected manual link state")
			}
		})
	}
}

func prepareNpmManualCase(t *testing.T, mode string, command *exec.Cmd, prefix string) string {
	t.Helper()
	directory := filepath.Join(prefix, "share", "man")
	switch mode {
	case "partial":
		if err := os.Remove(filepath.Join(directory, "man7", "conductor-workers.7")); err != nil {
			t.Fatal(err)
		}
	case "foreign":
		target := filepath.Join(t.TempDir(), "foreign.1")
		if err := os.WriteFile(target, []byte("foreign manual"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(directory, "man1", "conductor.1")
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			data, err := os.ReadFile(target)
			if err != nil || string(data) != "foreign manual" {
				t.Errorf("modified foreign manual: %v: %s", err, data)
			}
		})
	case "override":
		directory = t.TempDir()
		command.Args = append(command.Args, "--output", directory)
	}

	return directory
}

func TestManUnwritablePrefix(t *testing.T) {
	t.Parallel()
	command, prefix, _ := installedManCLI(t, false)
	if os.Getuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	if err := os.Chmod(prefix, 0o500); err != nil { //nolint:gosec // Deliberately read-only test directory.
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(prefix, 0o700) }) //nolint:gosec // Restore executable test directory permissions.
	out, err := command.CombinedOutput()
	for _, term := range []string{filepath.Join(prefix, "share", "man"), "permission denied", "--output DIRECTORY"} {
		if err == nil || !bytes.Contains(out, []byte(term)) {
			t.Fatalf("expected %q: %v: %s", term, err, out)
		}
	}
}

func TestManSearchPathWarning(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"included", "excluded", "failure"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			command, prefix, _ := installedManCLI(t, false)
			directory := filepath.Join(prefix, "share", "man")
			script := "#!/bin/sh\n[ -d \"$EXPECTED_MAN_DIR\" ] || exit 90\n[ \"$1\" = -q ] || exit 91\nprintf '%s\\n' \"$MANPATH\"\n"
			if mode == "failure" {
				script = "#!/bin/sh\nexit 1\n"
			}
			if err := os.WriteFile(filepath.Join(prefix, "bin", "manpath"), []byte(script), 0o700); err != nil { //nolint:gosec // Test search-path utility.
				t.Fatal(err)
			}
			search := t.TempDir()
			if mode == "included" {
				search += string(os.PathListSeparator) + directory
			}
			command.Env = append(command.Env, "MANPATH="+search, "EXPECTED_MAN_DIR="+directory)
			var stderr bytes.Buffer
			command.Stderr = &stderr
			out, err := command.Output()
			if err != nil {
				t.Fatalf("install: %v: %s %s", err, out, &stderr)
			}
			if mode == "excluded" {
				if !strings.Contains(stderr.String(), directory) || !strings.Contains(stderr.String(), "MANPATH") {
					t.Fatalf("missing search-path warning: %s", &stderr)
				}
			} else if stderr.Len() != 0 {
				t.Fatalf("unexpected warning: %s", &stderr)
			}
		})
	}
}
