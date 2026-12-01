package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/spf13/cobra"
)

func TestManSourceCoverage(t *testing.T) {
	t.Parallel()
	entries, err := manualSources.ReadDir("manual/man1")
	if err != nil {
		t.Fatal(err)
	}
	unclaimed := make(map[string]bool, len(entries))
	for _, entry := range entries {
		unclaimed[entry.Name()] = true
	}
	check := func(command *cobra.Command) {
		name := strings.ReplaceAll(command.CommandPath(), " ", "-") + ".md"
		path := "manual/man1/" + name
		source, err := manualSources.ReadFile(path)
		if err != nil {
			t.Errorf("%s: add cmd/%s: %v", command.CommandPath(), path, err)
		} else if strings.TrimSpace(string(source)) == "" {
			t.Errorf("cmd/%s needs a manual description", path)
		}
		delete(unclaimed, name)
	}
	check(rootCmd)
	for _, child := range rootCmd.Commands() {
		if child.IsAvailableCommand() && !child.IsAdditionalHelpTopicCommand() {
			check(child)
		}
	}
	for name := range unclaimed {
		t.Errorf("cmd/manual/man1/%s must correspond to the root or a public top-level command", name)
	}
}

func TestManGeneratesDescendantsWithoutSources(t *testing.T) {
	t.Parallel()
	root := &cobra.Command{Use: "conductor"}
	group := &cobra.Command{Use: "workflow"}
	command := &cobra.Command{
		Use: "nested", Short: "Nested command", Long: "Description from Cobra",
		Example: "conductor workflow nested --sample value",
	}
	command.Flags().String("sample", "default", "Sample flag from Cobra")
	root.AddCommand(group)
	group.AddCommand(command)
	directory := t.TempDir()
	if err := writeCommandManPages(command, directory); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(filepath.Join(directory, "conductor-workflow-nested.1"))
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{"Description from Cobra", "Sample flag from Cobra", "default", "EXAMPLE", "SEE ALSO"} {
		if !bytes.Contains(page, []byte(term)) {
			t.Errorf("generated page missing %q", term)
		}
	}
}

func TestManRequiresSource(t *testing.T) {
	t.Parallel()
	command := &cobra.Command{Use: "undocumented", Short: "Help alone is insufficient"}
	err := writeCommandManPages(command, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "manual/man1/undocumented.md") {
		t.Fatalf("expected missing manual source error, got %v", err)
	}
}

func TestManPreservesHelp(t *testing.T) {
	t.Parallel()
	command := &cobra.Command{Use: "conductor <argument>", Long: "Brief help"}
	directory := t.TempDir()
	if err := writeCommandManPages(command, directory); err != nil {
		t.Fatal(err)
	}
	if command.Long != "Brief help" || command.Use != "conductor <argument>" {
		t.Fatalf("manual generation changed help: Long=%q Use=%q", command.Long, command.Use)
	}
	page, err := os.ReadFile(filepath.Join(directory, "conductor.1"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(page, []byte("QUICK START")) {
		t.Fatal("command manual omitted its source prose")
	}
	if !bytes.Contains(page, []byte("<argument>")) {
		t.Fatal("Markdown rendering dropped the argument placeholder")
	}
}

func TestManExport(t *testing.T) {
	t.Parallel()
	directory := filepath.Join(t.TempDir(), "share", "man")
	export := func() {
		t.Helper()
		command := offlineCLI(t, "--server", "https://manual-secret.invalid", "--auth-token", "manual-secret-token", "man", "--output", directory)
		if out, err := command.CombinedOutput(); err != nil || len(out) != 0 {
			t.Fatalf("export: %v: %s", err, out)
		}
	}
	export()
	checkCommandManuals(t, rootCmd, directory)
	for _, hidden := range []string{"conductor-__complete.1", "conductor-__completeNoDesc.1"} {
		if _, err := os.Stat(filepath.Join(directory, "man1", hidden)); !os.IsNotExist(err) {
			t.Errorf("unexpected hidden page %s: %v", hidden, err)
		}
	}

	pages := readManuals(t, directory)
	checkManualContent(t, pages)
	export()
	for name, page := range readManuals(t, directory) {
		if pages[name] != page {
			t.Errorf("%s changed on repeated export", name)
		}
	}

	checkManualRendering(t, pages)
}

func checkManualContent(t *testing.T, pages map[string]string) {
	t.Helper()
	for name, terms := range map[string][]string{
		"man1/conductor-auth.1":                  {"BROWSER APPROVAL", "CLI_APPROVAL", "config save", "default_app"},
		"man1/conductor-auth-create-api-key.1":   {"conductor-auth(1)", "no-browser", "timeout"},
		"man1/conductor-integration.1":           {"INTERACTIVE CREATION", "$.env.VAR", "hidden prompt", "AI MODELS"},
		"man1/conductor-integration-create.1":    {"conductor-integration(1)", "interactive", "advanced"},
		"man1/conductor-integration-models.1":    {"available"},
		"man1/conductor-integration-add-model.1": {"model"},
		"man1/conductor.1":                       {"QUICK START", "config save", "RUN A WORKFLOW", "conductor-workflow(1)"},
		"man1/conductor-workflow-start.1":        {"SYNOPSIS", "OPTIONS", "INHERITED", "auth", "SEE ALSO", "conductor-workflow(1)"},
		"man1/conductor-workflow.1":              {"SYNCHRONOUS EXECUTION", "response can arrive while the workflow is still running"},
		"man1/conductor-worker-stdio.1":          {"conductor-worker(1)", "task JSON from stdin"},
		"man1/conductor-worker.1":                {"TASK_TYPE", "EXECUTION_ID", "IN_PROGRESS", "nonzero", "worker-code", "100-second"},
		"man7/conductor-workers.7":               {"python3", "RUN THE WORKFLOW", "conductor-worker(1)"},
		"man7/conductor-configuration.7":         {"CONDUCTOR_PROFILE", "config.yaml", "production", "masks"},
		"man7/conductor-server.7":                {"VERSION", "foreground", "Java 25"},
		"man7/conductor-schedules.7":             {"daily_task", "paused", "replacement", "zoneId", "UTC"},
	} {
		for _, term := range terms {
			if !strings.Contains(strings.ReplaceAll(pages[name], `\-`, "-"), term) {
				t.Errorf("%s missing %q", name, term)
			}
		}
	}
	for name, page := range pages {
		if strings.ContainsFunc(page, func(r rune) bool { return unicode.Is(unicode.So, r) || r == '\ufe0f' || r == '\u20e3' }) {
			t.Errorf("%s contains pictographs or emoji", name)
		}
		if strings.Contains(page, "manual-secret") || strings.Contains(page, "Auto generated") || strings.ContainsAny(page, "\x1b\r") {
			t.Errorf("%s contains runtime values or terminal controls", name)
		}
		if strings.Contains(page, "\n.EX\n") || strings.Contains(page, "\n.EE\n") {
			t.Errorf("%s uses nonportable literal macros", name)
		}
	}
}

func checkManualRendering(t *testing.T, pages map[string]string) {
	t.Helper()
	groff, err := exec.LookPath("groff")
	if err != nil {
		return
	}
	for name, page := range pages {
		command := exec.CommandContext(t.Context(), groff, "-man", "-Tutf8")
		command.Stdin = strings.NewReader(page)
		var stderr bytes.Buffer
		command.Stderr = &stderr
		if out, err := command.Output(); err != nil || stderr.Len() != 0 || len(out) == 0 {
			t.Errorf("render %s: %v: %s", name, err, &stderr)
		}
	}
}

func checkCommandManuals(t *testing.T, cmd *cobra.Command, directory string) {
	t.Helper()
	path := filepath.Join(directory, "man1", strings.ReplaceAll(cmd.CommandPath(), " ", "-")+".1")
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
	for _, child := range cmd.Commands() {
		if child.IsAvailableCommand() && !child.IsAdditionalHelpTopicCommand() {
			checkCommandManuals(t, child, directory)
		}
	}
}

func readManuals(t *testing.T, directory string) map[string]string {
	t.Helper()
	pages := map[string]string{}
	for _, section := range []string{"man1", "man7"} {
		entries, err := os.ReadDir(filepath.Join(directory, section))
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			data, err := os.ReadFile(filepath.Join(directory, section, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			pages[section+"/"+entry.Name()] = string(data)
		}
	}
	return pages
}

func TestDocumentationUsageErrors(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"man", "--output", ""}, {"man", "--output", " "}, {"man", "extra"}, {"man", "--output", file},
		{"completion", "unknown"}, {"completion", "bash", "extra"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			command := offlineCLI(t, args...)
			out, err := command.CombinedOutput()
			if err == nil || !bytes.Contains(out, []byte("ERROR")) {
				t.Fatalf("expected usage or write error: %v: %s", err, out)
			}
		})
	}
}

func TestDocumentationHelp(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"completion"}, {"completion", "--help"}, {"help", "completion"},
		{"completion", "bash", "--help"}, {"completion", "zsh", "--help"},
		{"completion", "fish", "--help"}, {"completion", "powershell", "--help"},
		{"man", "--help"}, {"help", "man"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			command := offlineCLI(t, args...)
			var stderr bytes.Buffer
			command.Stderr = &stderr
			out, err := command.Output()
			if err != nil || stderr.Len() != 0 || !bytes.Contains(out, []byte("USAGE")) {
				t.Fatalf("help: %v stdout=%s stderr=%s", err, out, &stderr)
			}
		})
	}
}

func TestManInstallDirectory(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"default", "xdg", "relative-xdg", "override"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			command := offlineCLI(t, "--profile", "missing-profile", "man")
			directory := filepath.Join(command.Dir, ".local", "share", "man")
			switch mode {
			case "xdg":
				dataHome := filepath.Join(t.TempDir(), "user data")
				command.Env = append(command.Env, "XDG_DATA_HOME="+dataHome)
				directory = filepath.Join(dataHome, "man")
			case "relative-xdg":
				command.Env = append(command.Env, "XDG_DATA_HOME=relative-data")
			case "override":
				directory = filepath.Join(t.TempDir(), "manuals")
				command.Args = append(command.Args, "--output", directory)
				command.Env = append(command.Env, "HOME=", "USERPROFILE=", "XDG_DATA_HOME=relative-data")
			}
			out, err := command.CombinedOutput()
			if err != nil {
				t.Fatalf("install: %v: %s", err, out)
			}
			if mode != "override" && string(out) != "Installed man pages in "+directory+"\n" {
				t.Errorf("unexpected installation message: %s", out)
			}
			checkManualContent(t, readManuals(t, directory))
			if mode == "relative-xdg" {
				if _, err := os.Stat(filepath.Join(command.Dir, "relative-data")); !os.IsNotExist(err) {
					t.Errorf("relative XDG_DATA_HOME must be ignored: %v", err)
				}
			}
		})
	}
}

func TestManInstallWithoutHome(t *testing.T) {
	t.Parallel()
	command := offlineCLI(t, "man")
	command.Env = append(command.Env, "HOME=", "USERPROFILE=")
	out, err := command.CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte("use --output to choose one")) {
		t.Fatalf("expected actionable missing-home error: %v: %s", err, out)
	}
}
