package core

import (
	"context"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

func (s *Service) Runs(ctx context.Context, resourceID, state string) ([]foundry.Run, error) {
	runs, err := s.API.FindRuns(ctx, resourceID, state)
	return normalizeRuns(runs), err
}

func (s *Service) Run(ctx context.Context, id string, monitor bool, policy WaitPolicy) (foundry.Run, error) {
	if !monitor {
		return s.run(ctx, id)
	}
	r, err := s.awaitRun(ctx, "Monitor", id, policy.duration(), time.Time{})
	if r == nil {
		return foundry.Run{}, err
	}
	return *r, err
}

func (s *Service) CancelRun(ctx context.Context, id string, policy WaitPolicy) (foundry.Accepted, error) {
	accepted, err := s.API.CancelRun(ctx, id)
	if err != nil || !policy.Enabled {
		return accepted, err
	}
	// Cancellation is the desired result here, unlike a deployment wait.
	r, err := s.observeRun(ctx, "Cancel", id, policy.duration(), accepted.PollAfter)
	if err == nil {
		accepted.State = r.State
		if r.State == "FAILED" {
			err = runFailure(r, id)
		}
	}
	return accepted, err
}
