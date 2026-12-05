package foundry

import "context"

// TODO: Implement snapshot list, take, and resume when Foundry v1 exposes snapshot routes.
func (c *Client) ListSnapshots(_ context.Context, _ string) ([]Snapshot, error) {
	return nil, unsupported("snapshots")
}
func (c *Client) TakeSnapshot(_ context.Context, _, _ string) (SnapshotAccepted, error) {
	return SnapshotAccepted{}, unsupported("snapshots")
}
func (c *Client) ResumeSnapshot(_ context.Context, _, _ string) (Accepted, error) {
	return Accepted{}, unsupported("snapshots")
}
