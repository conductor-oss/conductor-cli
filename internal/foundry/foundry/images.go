package foundry

import (
	"context"
	"net/http"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

func (c *Client) GetArtifact(ctx context.Context, id string) (Artifact, error) {
	var result Artifact
	err := c.do(ctx, http.MethodGet, foundryurl.Paths().Artifact(id), nil, nil, &result)
	return result, err
}
func (c *Client) PrepareArtifact(ctx context.Context, name, uploadID string) (Accepted, error) {
	var result Accepted
	err := c.do(ctx, http.MethodPost, foundryurl.Paths().PrepareArtifact(), nil, struct {
		Name     string `json:"name"`
		UploadID string `json:"uploadId"`
	}{name, uploadID}, &result)
	return result, err
}
