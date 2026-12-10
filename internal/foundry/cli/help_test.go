package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestWaitFlagDiscovery(t *testing.T) {
	for _, args := range [][]string{
		{"deploy"}, {"update"}, {"delete"}, {"start"}, {"stop"}, {"scale"},
		{"take-snapshot"},
		{"resume-snapshot"},
		{"rollback"},
		{"runtime", "apply"}, {"runs", "cancel"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			code, out, stderr := invoke(t, "", append(slices.Clone(args), "--help"), "")
			if code != 0 || !strings.Contains(out, "--wait ") || strings.Contains(out, "--no-wait") {
				t.Fatalf("exit=%d stdout=%s stderr=%s", code, out, stderr)
			}
			code, _, stderr = invoke(t, "", append(slices.Clone(args), "--no-wait"), "")
			if code != 2 || !strings.Contains(stderr, "unknown flag: --no-wait") {
				t.Fatalf("exit=%d stderr=%s", code, stderr)
			}
		})
	}
}

func TestCommandLongWordLimit(t *testing.T) {
	const maxWords = 80
	var check func(*cobra.Command)
	check = func(cmd *cobra.Command) {
		t.Run(cmd.CommandPath(), func(t *testing.T) {
			if words := len(strings.Fields(cmd.Long)); words > maxWords {
				t.Errorf("Long has %d words; maximum is %d. Move details to a topic man page and link it from Long (see CONTRIBUTING.md).", words, maxWords)
			}
		})
		for _, child := range cmd.Commands() {
			check(child)
		}
	}
	check((&app{}).command())
}
