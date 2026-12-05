package foundry

import (
	"context"
	"net/http"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

func (c *Client) GenerateUploadURL(ctx context.Context, workspaceID string) (UploadTicket, error) {
	var result UploadTicket
	err := c.do(ctx, http.MethodPost, foundryurl.Paths().GenerateUploadURL(), nil, struct {
		WorkspaceID string `json:"workspaceId"`
	}{workspaceID}, &result)
	return result, err
}
