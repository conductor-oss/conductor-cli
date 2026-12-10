package cmd

import (
	"github.com/conductor-oss/conductor-cli/internal/foundry/buildinfo"
	foundrycli "github.com/conductor-oss/conductor-cli/internal/foundry/cli"
	"github.com/spf13/cobra"
)

func configureFoundryCommand(root *cobra.Command, args []string) (*cobra.Command, func(*cobra.Command, error) int) {
	buildinfo.SetOverrides(Version, Commit, Date)
	command, finish := foundrycli.NewCommand(args, foundrycli.StandardStreams(), foundrycli.Environment())
	command.GroupID = "development"
	root.AddCommand(command)
	return command, finish
}

func includeFoundryManuals(root *cobra.Command) func() {
	for _, child := range root.Commands() {
		if child.Name() == "deployments" {
			root.RemoveCommand(child)
			manual := foundrycli.ManualCommand()
			manual.GroupID = "development"
			root.AddCommand(manual)
			return func() { root.RemoveCommand(manual); root.AddCommand(child) }
		}
	}
	manual := foundrycli.ManualCommand()
	manual.GroupID = "development"
	root.AddCommand(manual)
	return func() { root.RemoveCommand(manual) }
}
