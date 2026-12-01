package foundry

import (
	"context"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
)

func unsupported(operation string) error {
	// See docs/api-limitations.md.
	return fault.New(6, "Foundry v1 does not support "+operation)
}
func (c *Client) GetTags(_ context.Context, _ string) (map[string]string, error) {
	return nil, unsupported("deployment tags")
}
func (c *Client) AddTags(_ context.Context, _ string, _ map[string]string) (map[string]string, error) {
	return nil, unsupported("deployment tags")
}
func (c *Client) DeleteTags(_ context.Context, _ string, _ []string) (map[string]string, error) {
	return nil, unsupported("deployment tags")
}
func (c *Client) RequireTagReads(_ context.Context) error  { return unsupported("deployment tags") }
func (c *Client) RequireTagWrites(_ context.Context) error { return unsupported("deployment tags") }
