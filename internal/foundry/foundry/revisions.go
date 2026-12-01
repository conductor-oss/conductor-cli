package foundry

import (
	"context"
	"fmt"
	"net/http"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

func (c *Client) ListRevisions(ctx context.Context, id string) ([]Revision, error) {
	return pages[Revision](ctx, c, foundryurl.Paths().Revisions(id), nil)
}

// CLI version numbers are deployment-local labels; the route requires a revision UUID.
func (c *Client) GetRevision(ctx context.Context, id string, version uint32) (Revision, error) {
	items, err := c.ListRevisions(ctx, id)
	if err != nil {
		return Revision{}, err
	}
	for _, item := range items {
		if item.Revision == fmt.Sprintf("v%d", version) {
			return item, nil
		}
	}
	return Revision{}, fault.New(3, fmt.Sprintf("revision v%d not found", version))
}
func (c *Client) RollbackDeployment(_ context.Context, _ string, _ uint32) (Accepted, error) {
	// TODO: Implement rollback when Foundry v1 provides a rollback route and artifact upgrade support.
	return Accepted{}, unsupported("rollback (artifact upgrade is not implemented)")
}
func (c *Client) UpgradeDeployment(ctx context.Context, id, artifactID string) (Accepted, error) {
	var result Accepted
	err := c.do(ctx, http.MethodPost, foundryurl.Paths().UpgradeDeployment(id), nil, struct {
		ArtifactID string `json:"artifactId"`
	}{artifactID}, &result)
	return result, err
}
func (c *Client) RequireRevisionCreation(_ context.Context, _ string) error {
	// TODO: Enable artifact updates once Foundry v1 implements upgradeDeployment.
	// OPTIONS advertises the upgrade stub and cannot prove it is implemented.
	return unsupported("artifact upgrade")
}
