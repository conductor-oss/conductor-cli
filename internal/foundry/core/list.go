package core

import (
	"context"
	"slices"
	"strings"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

type ListRequest struct {
	WithoutResources bool
	Name             string
	IgnoreCase       bool
	Tags             map[string]string
	Status           string
}

func validateStatus(status string) error {
	if !slices.Contains([]string{"", "PROVISIONING", "READY", "DEGRADED", "UPDATING", "STOPPING", "STOPPED", "STARTING", "DELETING", "FAILED", "UNKNOWN"}, strings.ToUpper(status)) {
		return fault.New(2, "invalid status: "+status)
	}
	return nil
}

// List fetches matching sandboxes with their latest Run summaries.
func (s *Service) List(ctx context.Context, req ListRequest) ([]Sandbox, error) {
	if err := validateStatus(req.Status); err != nil {
		return nil, err
	}
	if len(req.Tags) > 0 {
		if err := s.API.RequireTagReads(ctx); err != nil {
			return nil, err
		}
	}
	items, err := s.listSandboxes(ctx, foundry.DeploymentFilter{Name: req.Name, IgnoreCase: req.IgnoreCase, WithResources: !req.WithoutResources})
	if err != nil {
		return nil, err
	}
	if req.Status != "" {
		items = slices.DeleteFunc(items, func(item Sandbox) bool {
			return item.State != strings.ToUpper(req.Status)
		})
	}
	return items, nil
}
