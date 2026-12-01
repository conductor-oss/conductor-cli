package foundry

import (
	"context"
	"net/http"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

// RuntimeConfigurationChange replaces supplied collections; nil preserves them.
// Pointers distinguish an omitted field from an explicitly empty collection.
type RuntimeConfigurationChange struct {
	Args *[]string          `json:"args,omitempty"`
	Env  *map[string]string `json:"env,omitempty"`
}

type RuntimeOverrides struct {
	Args      *[]string          `json:"args,omitempty"`
	Env       *map[string]string `json:"env,omitempty"`
	Replicas  *int               `json:"replicas,omitempty"`
	Resources map[string]string  `json:"resources,omitempty"`
}

type RuntimeConfigurationStatus struct {
	Requested         RuntimeOverrides  `json:"requested"`
	Resolved          *RuntimeOverrides `json:"resolved,omitempty"`
	Applied           *RuntimeOverrides `json:"applied,omitempty"`
	ApplicationState  string            `json:"applicationState"`
	RolloutState      string            `json:"rolloutState"`
	DesiredReplicas   *int              `json:"desiredReplicas,omitempty"`
	UpdatedReplicas   *int              `json:"updatedReplicas,omitempty"`
	ReadyReplicas     *int              `json:"readyReplicas,omitempty"`
	AvailableReplicas *int              `json:"availableReplicas,omitempty"`
	TotalReplicas     *int              `json:"totalReplicas,omitempty"`
}

func (c *Client) ConfigureDeployment(ctx context.Context, id string, request RuntimeConfigurationChange) (Accepted, error) {
	var result Accepted
	err := c.do(ctx, http.MethodPost, foundryurl.Paths().ConfigureDeployment(id), nil, request, &result)
	return result, err
}
