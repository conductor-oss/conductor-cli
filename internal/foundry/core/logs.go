package core

import (
	"context"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

// Logs resolves one sandbox and forwards records without sorting or deduplication.
func (s *Service) Logs(ctx context.Context, ref Selector, options foundry.LogOptions, record func(foundry.LogRecord) error, warning func(foundry.LogWarning) error) error {
	if ref.Name == "-" || ref.ID == "-" {
		return fault.New(2, "logs requires one sandbox; stdin selectors are not supported")
	}
	if err := options.Validate(); err != nil {
		return err
	}
	id, err := s.Resolve(ctx, ref)
	if err != nil {
		return err
	}
	return s.API.StreamDeploymentLogs(ctx, id, options, record, warning)
}
