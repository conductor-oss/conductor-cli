package foundry

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

type DeploymentFilter struct {
	WithResources bool
	Name          string
	IgnoreCase    bool
}

func (c *Client) ListDeployments(ctx context.Context, filter DeploymentFilter) ([]Deployment, error) {
	query := url.Values{}
	if filter.WithResources {
		query.Set(foundryurl.QueryWithResources, "true")
	}
	if filter.Name != "" {
		query.Set(foundryurl.QueryName, filter.Name)
	}
	if filter.IgnoreCase {
		query.Set(foundryurl.QueryIgnoreCase, "true")
	}
	return pages[Deployment](ctx, c, foundryurl.Paths().Deployments(), query)
}
func (c *Client) FindDeploymentsByName(ctx context.Context, name string) ([]Deployment, error) {
	return pages[Deployment](ctx, c, foundryurl.Paths().Deployments(), url.Values{foundryurl.QueryName: {LiteralNamePattern(name)}})
}
func (c *Client) GetDeployment(ctx context.Context, id string) (Deployment, error) {
	var result Deployment
	err := c.do(ctx, http.MethodGet, foundryurl.Paths().Deployment(id), nil, nil, &result)
	return result, err
}

type CreateDeploymentRequest struct {
	Name          string                  `json:"name"`
	Kind          string                  `json:"kind"`
	ArtifactID    string                  `json:"artifactId"`
	WorkspaceID   string                  `json:"workspaceId"`
	Configuration DeploymentConfiguration `json:"configuration"`
}

func (c *Client) CreateDeployment(ctx context.Context, request CreateDeploymentRequest) (Accepted, error) {
	var result Accepted
	err := c.do(ctx, http.MethodPost, foundryurl.Paths().Deployments(), nil, request, &result)
	return result, err
}
func (c *Client) RetireDeployment(ctx context.Context, id string) (Accepted, error) {
	var result Accepted
	err := c.do(ctx, http.MethodDelete, foundryurl.Paths().Deployment(id), nil, nil, &result)
	return result, err
}
func (c *Client) StartDeployment(ctx context.Context, id string) (Accepted, error) {
	var result Accepted
	err := c.do(ctx, http.MethodPost, foundryurl.Paths().StartDeployment(id), nil, nil, &result)
	return result, err
}
func (c *Client) StopDeployment(ctx context.Context, id string) (Accepted, error) {
	var result Accepted
	err := c.do(ctx, http.MethodPost, foundryurl.Paths().StopDeployment(id), nil, nil, &result)
	return result, err
}
func (c *Client) ScaleDeployment(ctx context.Context, id string, replicas uint32) (Accepted, error) {
	var result Accepted
	err := c.do(ctx, http.MethodPost, foundryurl.Paths().ScaleDeployment(id), nil, struct {
		Replicas uint32 `json:"replicas"`
	}{replicas}, &result)
	return result, err
}
func (c *Client) GetRun(ctx context.Context, id string) (Run, error) {
	var result Run
	err := c.do(ctx, http.MethodGet, foundryurl.Paths().Run(id), nil, nil, &result)
	return result, err
}
func (c *Client) ListRuns(ctx context.Context, id string) ([]Run, error) {
	return pages[Run](ctx, c, foundryurl.Paths().Runs(), url.Values{foundryurl.QueryResourceID: {id}})
}

// LiteralNamePattern escapes glob metacharacters for an exact name filter.
func LiteralNamePattern(name string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`).Replace(name)
}
