package foundry

import (
	"context"
	"net/http"
	"net/url"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/ordering"
)

// DefaultRunSort orders Run history newest first, with stable identity ties.
const DefaultRunSort = "-createdAt,runId"

var defaultRunOrder = ordering.MustParse(Run{}, DefaultRunSort)

// CompareRuns uses the default history order for display and latest-run selection.
func CompareRuns(a, b Run) int { return defaultRunOrder.Compare(a, b) }

func (c *Client) FindRuns(ctx context.Context, resourceID, state string) ([]Run, error) {
	query := url.Values{}
	if resourceID != "" {
		query.Set(foundryurl.QueryResourceID, resourceID)
	}
	if state != "" {
		query.Set(foundryurl.QueryState, state)
	}
	return pages[Run](ctx, c, foundryurl.Paths().Runs(), query)
}

func (c *Client) CancelRun(ctx context.Context, id string) (Accepted, error) {
	var result Accepted
	err := c.do(ctx, http.MethodPost, foundryurl.Paths().CancelRun(id), nil, nil, &result)
	return result, err
}
