package foundry

import (
	"context"
	"net/http"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

type WorkspaceProfileReference struct {
	ID      string `json:"id"`
	Version int32  `json:"version"`
}

type Workspace struct {
	ID              string                     `json:"id"`
	Name            string                     `json:"name"`
	State           string                     `json:"state"`
	DestinationName string                     `json:"destinationName"`
	Profile         *WorkspaceProfileReference `json:"profile,omitempty"`
	Description     string                     `json:"description,omitempty"`
}

type CreateWorkspaceRequest struct {
	Name            string                    `json:"name"`
	Profile         WorkspaceProfileReference `json:"profile"`
	DestinationName string                    `json:"destinationName"`
	Description     string                    `json:"description,omitempty"`
}

// CreateWorkspace returns the workspace created with the selected profile version.
func (c *Client) CreateWorkspace(ctx context.Context, request CreateWorkspaceRequest) (Workspace, error) {
	var result Workspace
	err := c.do(ctx, http.MethodPost, foundryurl.Paths().Workspaces(), nil, request, &result)
	return result, err
}

// ListWorkspaces returns all workspaces accessible to the authenticated caller.
func (c *Client) ListWorkspaces(ctx context.Context) ([]Workspace, error) {
	return pages[Workspace](ctx, c, foundryurl.Paths().Workspaces(), nil)
}
