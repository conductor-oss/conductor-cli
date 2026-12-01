package core

import (
	"context"
	"fmt"
	"strings"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
)

func (s *Service) resolveWorkspace(ctx context.Context) (string, error) {
	if s.Connection.Target != "" {
		return s.resolveTarget(ctx)
	}
	if strings.TrimSpace(s.Connection.WorkspaceID) != "" {
		return s.Connection.WorkspaceID, nil
	}
	workspaces, err := s.API.ListWorkspaces(ctx)
	if err != nil {
		return "", err
	}
	switch len(workspaces) {
	case 0:
		return "", fault.New(2, "no accessible workspaces; ask a Foundry tenant admin to assign workspace access (EDITOR to deploy)")
	case 1:
		id := workspaces[0].ID
		if strings.TrimSpace(id) == "" {
			return "", fault.New(1, "Foundry workspace response omitted workspace ID")
		}
		s.emit("Workspace", id)
		return id, nil
	default:
		return "", fault.New(2, "multiple accessible workspaces; specify --workspace-id or FOUNDRY_WORKSPACE_ID")
	}
}

func (s *Service) resolveTarget(ctx context.Context) (string, error) {
	workspaces, err := s.API.ListWorkspaces(ctx)
	if err != nil {
		return "", err
	}
	var ids []string
	for _, workspace := range workspaces {
		if workspace.ID == s.Connection.Target || workspace.Name == s.Connection.Target {
			if strings.TrimSpace(workspace.ID) == "" {
				return "", fault.New(1, "Foundry workspace response omitted workspace ID")
			}
			ids = append(ids, workspace.ID)
		}
	}
	switch len(ids) {
	case 0:
		return "", fault.New(3, "workspace not found: "+s.Connection.Target)
	case 1:
		if s.Connection.WorkspaceID != "" && s.Connection.WorkspaceID != ids[0] {
			return "", fault.New(2, "--workspace-id or FOUNDRY_WORKSPACE_ID must match the workspace selected by --target or FOUNDRY_TARGET")
		}
		s.emit("Workspace", ids[0])
		return ids[0], nil
	default:
		return "", fault.New(4, fmt.Sprintf("ambiguous workspace %q; specify a workspace ID with --target or FOUNDRY_TARGET", s.Connection.Target))
	}
}
