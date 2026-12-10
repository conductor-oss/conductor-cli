package cli

import (
	"errors"
	"syscall"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/render"
	"github.com/spf13/cobra"
)

func (a *app) workspaceCommand() *cobra.Command {
	parent := &cobra.Command{Use: "workspace", Short: "Manage Foundry workspaces", Args: cobra.NoArgs}
	parent.AddCommand(a.workspaceListCommand(), a.workspaceCreateCommand())
	return parent
}

func (a *app) workspaceListCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use: "list", Short: "List accessible workspaces", Args: cobra.NoArgs,
		Long:    "List all pages of workspaces accessible to the selected identity, including their names, IDs, states, and destinations. Workspace selectors (--target, --workspace-id, and their environment variables) do not filter this list.",
		Example: "  conductor deployments workspace list\n  conductor deployments workspace list --json",
	}
	var sortBy string
	addSortFlag(cmd, foundry.Workspace{}, &sortBy)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := a.validateOutput(true); err != nil {
			return err
		}
		order, err := resolveSort(cmd, foundry.Workspace{}, sortBy)
		if err != nil {
			return err
		}
		if err = a.prepare(cmd); err != nil {
			return err
		}
		defer a.service.API.CloseIdleConnections()
		items, err := a.service.API.ListWorkspaces(cmd.Context())
		if err != nil {
			return err
		}
		if err = order.Apply(items); err != nil {
			return err
		}
		a.progress.complete()
		err = render.Result(a.streams.Out, items, a.mode)
		if err != nil && !errors.Is(err, syscall.EPIPE) {
			return fault.From(err)
		}
		return err
	}
	return cmd
}
