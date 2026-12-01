package cli

import (
	"errors"
	"maps"
	"strings"
	"syscall"

	"github.com/conductor-oss/conductor-cli/internal/cliconfig"
	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/render"
	"github.com/spf13/cobra"
)

// NewCommand builds the Foundry subtree and its result handler.
func NewCommand(args []string, streams Streams, env map[string]string) (*cobra.Command, func(*cobra.Command, error) int) {
	a := &app{dirs: config.DefaultDirectories(), streams: streams, env: maps.Clone(env)}
	root := a.command()
	root.Short = "Manage Foundry sandboxes and artifacts (experimental)"
	root.Long = "Experimental Foundry commands.\n\n" + root.Long
	preRun := root.PersistentPreRunE
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		a.streams.In, a.streams.Out, a.streams.Err = cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
		if cmd.Root() != root {
			flags := cmd.Root().PersistentFlags()
			for _, name := range []string{"verbose", "yes"} {
				if flags.Changed(name) && !root.PersistentFlags().Changed(name) {
					_ = root.PersistentFlags().Set(name, flags.Lookup(name).Value.String())
				}
			}
			a.dirs.Profile = a.env["CONDUCTOR_PROFILE"]
			if value, _ := flags.GetString("profile"); value != "" {
				a.dirs.Profile = value
			}
			if !cliconfig.IsDefault(a.dirs.Profile) {
				delete(a.env, "FOUNDRY_CONFIG")
			}
			if value, _ := flags.GetString("config"); value != "" {
				a.env["FOUNDRY_CONFIG"] = value
			}
		}
		return preRun(cmd, args)
	}
	var silence func(*cobra.Command)
	silence = func(cmd *cobra.Command) {
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		for _, child := range cmd.Commands() {
			silence(child)
		}
	}
	silence(root)
	return root, func(executed *cobra.Command, err error) int { return a.finish(executed, err, args) }
}

func foundryCommand(cmd *cobra.Command) *cobra.Command {
	for cmd.Parent() != nil && cmd.Name() != "foundry" {
		cmd = cmd.Parent()
	}
	return cmd
}

func (a *app) finish(executed *cobra.Command, err error, args []string) int {
	if a.progress != nil {
		a.progress.finish()
	}
	if errors.Is(err, syscall.EPIPE) {
		return 0
	}
	if err == nil {
		return a.code
	}
	if !isOperational(err) {
		usage := fault.New(2, err.Error())
		usage.Hint = "Run " + executed.CommandPath() + " --help for usage."
		err = usage
	}
	a.resolveErrorDisplay(executed, args)
	_ = render.Error(a.streams.Err, err, a.mode)
	return fault.From(err).Exit
}

// Arguments resolves the logs -f shorthand before Cobra discovers the command.
func Arguments(root *cobra.Command, args []string) []string {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if consumesFlagValue(arg, root.Root().PersistentFlags()) {
			i++
			continue
		}
		if arg == "foundry" {
			prefix := append([]string{}, args[:i+1]...)
			return append(prefix, logsArguments(root, args[i+1:])...)
		}
		if arg == "--" {
			break
		}
	}
	return args
}

// ManualCommand includes experimental notices for all Foundry operations.
func ManualCommand() *cobra.Command {
	cmd, _ := NewCommand(nil, Streams{}, nil)
	var mark func(*cobra.Command)
	mark = func(c *cobra.Command) {
		if !strings.Contains(c.Long, "Experimental") {
			c.Long = "Experimental Foundry command.\n\n" + c.Long
		}
		for _, child := range c.Commands() {
			mark(child)
		}
	}
	mark(cmd)
	return cmd
}
