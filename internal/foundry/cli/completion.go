package cli

import (
	"path/filepath"

	"github.com/spf13/cobra"
)

func configureCompletion(root *cobra.Command) {
	// TODO: Complete remote names, IDs, versions, tags, profiles, destinations,
	// and task definitions only from a bounded local cache; never fetch on Tab.
	// TODO: Avoid credential helpers, plugin processes, and recursive project or
	// archive inspection on Tab; any future discovery needs a bounded local source.
	directive := cobra.ShellCompDirectiveNoFileComp
	root.CompletionOptions.DefaultShellCompDirective = &directive
	_ = root.RegisterFlagCompletionFunc("color", cobra.FixedCompletions([]string{"auto", "always", "never"}, directive))
	_ = root.RegisterFlagCompletionFunc("timezone", cobra.FixedCompletions([]string{"local", "utc"}, directive))
	_ = root.RegisterFlagCompletionFunc("directory", cobra.FixedCompletions(nil, cobra.ShellCompDirectiveFilterDirs))
}

func completePath(directive cobra.ShellCompDirective) cobra.CompletionFunc {
	return func(cmd *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		directory, _ := cmd.Flags().GetString("directory")
		if directory != "" && !filepath.IsAbs(toComplete) {
			// TODO: Complete relative paths under --directory without changing cwd
			// or walking the directory tree. Shell fallback uses the shell's cwd.
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return nil, directive
	}
}

func completeConfig(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	var values []string
	if len(args) == 0 {
		values = []string{"display.ascii", "display.color", "display.timezone"}
	} else if cmd.Name() == "set" && len(args) == 1 {
		switch args[0] {
		case "display.ascii":
			values = []string{"true", "false"}
		case "display.color":
			values = []string{"auto", "always", "never"}
		case "display.timezone":
			values = []string{"local", "utc"}
		}
	}
	return values, cobra.ShellCompDirectiveNoFileComp
}
