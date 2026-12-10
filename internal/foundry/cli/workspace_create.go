package cli

import (
	"errors"
	"syscall"
	"unicode/utf16"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/render"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

func (a *app) workspaceCreateCommand() *cobra.Command {
	var request foundry.CreateWorkspaceRequest
	cmd := &cobra.Command{
		Use: "create", Short: "Create a workspace", Args: cobra.NoArgs,
		Long: `Create a workspace using an existing profile version and configured destination.
The destination must be allowed by the profile. Network access is defined by
the profile. Returns the ready workspace when creation completes.
Requires tenant-admin access. Use --target NAME or --workspace-id ID on
subsequent commands to select the new workspace.`,
		Example: "  conductor deployments workspace create --name demo --profile-id PROFILE_UUID --profile-version 1 --destination-name DESTINATION",
	}
	f := cmd.Flags()
	f.StringVarP(&request.Name, "name", "n", "", "New workspace name (1-200 UTF-16 code units)")
	f.StringVar(&request.Profile.ID, "profile-id", "", "Existing Workspace Profile UUID")
	f.Int32Var(&request.Profile.Version, "profile-version", 0, "Workspace Profile version to pin (1-2147483647)")
	f.StringVar(&request.DestinationName, "destination-name", "", "Configured destination allowed by the profile (1-200 UTF-16 code units)")
	f.StringVar(&request.Description, "description", "", "Workspace description (at most 2000 UTF-16 code units)")
	for _, name := range []string{"name", "profile-id", "profile-version", "destination-name"} {
		_ = cmd.MarkFlagRequired(name)
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := validateWorkspaceCreate(request); err != nil {
			return err
		}
		if err := a.prepare(cmd); err != nil {
			return err
		}
		defer a.service.API.CloseIdleConnections()
		workspace, err := a.service.API.CreateWorkspace(cmd.Context(), request)
		if err != nil {
			return err
		}
		a.progress.complete()
		err = render.Result(a.streams.Out, workspace, a.mode)
		if err != nil && !errors.Is(err, syscall.EPIPE) {
			return fault.From(err)
		}
		return err
	}
	return cmd
}

func validateWorkspaceCreate(request foundry.CreateWorkspaceRequest) error {
	for _, field := range []struct{ name, value string }{
		{"--name", request.Name}, {"--destination-name", request.DestinationName},
	} {
		if err := core.ValidateName(field.value); err != nil {
			return fault.New(2, field.name+": "+err.Error())
		}
	}
	if _, err := uuid.Parse(request.Profile.ID); err != nil {
		return fault.New(2, "--profile-id must be a UUID")
	}
	if request.Profile.Version < 1 {
		return fault.New(2, "--profile-version must be between 1 and 2147483647")
	}
	if len(utf16.Encode([]rune(request.Description))) > 2000 {
		return fault.New(2, "--description must contain at most 2000 UTF-16 code units")
	}
	return nil
}
