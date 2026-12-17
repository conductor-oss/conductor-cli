package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func manualReaderFixture(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("reader fixture requires a POSIX shell")
	}
	directory := t.TempDir()
	script := `#!/bin/sh
[ "$#" -eq 4 ] && [ "$1" = "-M" ] && [ -s "$2/man$3/$4.$3" ] || exit 91
printf 'view:%s:%s\n' "$3" "$4"
printf 'pager:%s\n' "$MANPAGER"
IFS= read -r input
printf 'stdin:%s\n' "$input"
printf 'reader stderr\n' >&2
exit "${CONDUCTOR_MAN_READER_EXIT:-0}"
`
	if err := os.WriteFile(filepath.Join(directory, "man"), []byte(script), 0o700); err != nil { //nolint:gosec // The test reader must be executable.
		t.Fatal(err)
	}
	return directory
}

func TestManView(t *testing.T) {
	t.Parallel()
	readerPath := manualReaderFixture(t)
	for _, tc := range []struct {
		args    []string
		section string
		name    string
	}{
		{[]string{"conductor"}, "1", "conductor"},
		{[]string{"workflow"}, "1", "conductor-workflow"},
		{[]string{"workflow-start"}, "1", "conductor-workflow-start"},
		{[]string{"conductor-workflow-start"}, "1", "conductor-workflow-start"},
		{[]string{"workers"}, "7", "conductor-workers"},
		{[]string{"7", "authentication"}, "7", "conductor-authentication"},
		{[]string{"conductor-workers"}, "7", "conductor-workers"},
		{[]string{"server"}, "1", "conductor-server"},
		{[]string{"1", "server"}, "1", "conductor-server"},
		{[]string{"7", "server"}, "7", "conductor-server"},
		{[]string{"7", "conductor-server"}, "7", "conductor-server"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			t.Parallel()
			temporary := t.TempDir()
			command := offlineCLI(t, append([]string{"--profile", "missing-profile", "man", "--view"}, tc.args...)...)
			command.Env = append(command.Env, "PATH="+readerPath, "TMPDIR="+temporary, "MANPAGER=custom-pager --option", "CONDUCTOR_AUTH_TOKEN=invalid-token")
			command.Stdin = strings.NewReader("reader input\n")
			var stderr bytes.Buffer
			command.Stderr = &stderr
			out, err := command.Output()
			want := "view:" + tc.section + ":" + tc.name + "\npager:custom-pager --option\nstdin:reader input\n"
			if err != nil || string(out) != want || stderr.String() != "reader stderr\n" {
				t.Fatalf("preview: %v stdout=%s stderr=%s", err, out, &stderr)
			}
			for _, directory := range []string{temporary, command.Dir} {
				entries, err := os.ReadDir(directory)
				if err != nil || len(entries) != 0 {
					t.Errorf("preview left files in %s: %v: %v", directory, err, entries)
				}
			}
		})
	}
}

func TestManViewInvalidArguments(t *testing.T) {
	t.Parallel()
	readerPath := manualReaderFixture(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "Use --view [section] page"},
		{[]string{"1", "workflow", "start"}, "Use --view [section] page"},
		{[]string{"2", "server"}, "Unsupported manual section"},
		{[]string{"1", "workers"}, "No manual page"},
		{[]string{"7", "workflow-start"}, "No manual page"},
		{[]string{"missing-page"}, "No manual page"},
		{[]string{"../server"}, "No manual page"},
		{[]string{"__complete"}, "No manual page"},
		{[]string{"--output", t.TempDir(), "workflow"}, "none of the others can be"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			t.Parallel()
			command := offlineCLI(t, append([]string{"man", "--view"}, tc.args...)...)
			command.Env = append(command.Env, "PATH="+readerPath)
			out, err := command.CombinedOutput()
			if err == nil || !strings.Contains(string(out), tc.want) || bytes.Contains(out, []byte("view:")) {
				t.Fatalf("expected %q without starting reader: %v: %s", tc.want, err, out)
			}
		})
	}
}

func TestManViewReaderFailure(t *testing.T) {
	t.Parallel()
	readerPath := manualReaderFixture(t)
	for _, missing := range []bool{false, true} {
		t.Run(map[bool]string{false: "exit", true: "missing"}[missing], func(t *testing.T) {
			t.Parallel()
			temporary := t.TempDir()
			command := offlineCLI(t, "man", "--view", "workflow")
			path := readerPath
			want := "exit status 23"
			if missing {
				path, want = t.TempDir(), "man is required; use --output"
			}
			command.Env = append(command.Env, "PATH="+path, "TMPDIR="+temporary, "CONDUCTOR_MAN_READER_EXIT=23")
			out, err := command.CombinedOutput()
			if err == nil || !strings.Contains(string(out), want) {
				t.Fatalf("expected reader failure %q: %v: %s", want, err, out)
			}
			entries, err := os.ReadDir(temporary)
			if err != nil || len(entries) != 0 {
				t.Fatalf("reader failure left temporary files: %v: %v", err, entries)
			}
		})
	}
}

func TestManViewCompletion(t *testing.T) {
	t.Parallel()
	for _, protocol := range []string{"__complete", "__completeNoDesc"} {
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"man", ""}, ":4\n"},
			{[]string{"man", "--view", "workers"}, "workers\n:4\n"},
			{[]string{"man", "--view", "serv"}, "server\nserver-logs\nserver-start\nserver-status\nserver-stop\nserver-update\n:4\n"},
			{[]string{"man", "--view", "7", ""}, "authentication\nconfiguration\ndeployments-artifacts\ndeployments-configuration\ndeployments-logs\ndeployments-runtime\nschedules\nserver\nworkers\n:4\n"},
			{[]string{"man", "--view", "1", "workers"}, ":4\n"},
			{[]string{"man", "--view", "7", "workflow"}, ":4\n"},
			{[]string{"man", "--view", "7", "conductor-s"}, "conductor-schedules\nconductor-server\n:4\n"},
			{[]string{"man", "--view", "conductor-workflow-st"}, "conductor-workflow-start\nconductor-workflow-status\n:4\n"},
			{[]string{"man", "--view", "1"}, "1\n:4\n"},
			{[]string{"man", "--view", "7"}, "7\n:4\n"},
			{[]string{"man", "--view", "workflow", ""}, ":4\n"},
			{[]string{"man", "--view", "7", "server", ""}, ":4\n"},
			{[]string{"man", "--view", "8", ""}, ":4\n"},
		} {
			t.Run(protocol+"/"+strings.Join(tc.args, " "), func(t *testing.T) {
				t.Parallel()
				command := offlineCLI(t, append([]string{protocol}, tc.args...)...)
				// Completion works without a man reader or a usable server configuration.
				command.Env = append(command.Env, "PATH="+t.TempDir(), "CONDUCTOR_AUTH_TOKEN=invalid-token")
				out, err := command.Output()
				if err != nil || string(out) != tc.want {
					t.Fatalf("completion: %v\ngot: %s\nwant: %s", err, out, tc.want)
				}
			})
		}
	}
}
