package cmd

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestCommandLongWordLimit(t *testing.T) {
	// Detailed prose and uncommon examples belong in the top-level manual or a guide.
	const maxWords = 60
	var check func(*cobra.Command)
	check = func(command *cobra.Command) {
		manual := command
		for manual.Parent() != nil && manual.Parent().Parent() != nil {
			manual = manual.Parent()
		}
		manualPath := strings.ReplaceAll(manual.CommandPath(), " ", "-")
		t.Run(command.CommandPath(), func(t *testing.T) {
			if words := len(strings.Fields(command.Long)); words > maxWords {
				t.Errorf("Long has %d words; maximum is %d. Move details to cmd/manual/man1/%s.md or a man7 guide.", words, maxWords, manualPath)
			}
			if words := len(strings.Fields(command.Example)); words > 40 {
				t.Errorf("Example has %d words; maximum is 40. Move uncommon examples to cmd/manual/man1/%s.md or a man7 guide.", words, manualPath)
			}
		})
		for _, child := range command.Commands() {
			check(child)
		}
	}
	check(rootCmd)
}
