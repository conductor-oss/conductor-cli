package cmd

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestCommandLongWordLimit(t *testing.T) {
	// Allow inline examples and worker protocol details.
	const maxWords = 150
	var check func(*cobra.Command)
	check = func(command *cobra.Command) {
		t.Run(command.CommandPath(), func(t *testing.T) {
			if words := len(strings.Fields(command.Long)); words > maxWords {
				t.Errorf("Long has %d words; maximum is %d. Keep the description concise and use the Example field for command examples.", words, maxWords)
			}
		})
		for _, child := range command.Commands() {
			check(child)
		}
	}
	check(rootCmd)
}
