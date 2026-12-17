package core

import (
	"context"
	"strings"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

func (s *Service) run(ctx context.Context, id string) (foundry.Run, error) {
	r, err := s.API.GetRun(ctx, id)
	if r.Stages == nil {
		r.Stages = []foundry.Stage{}
	}
	return r, err
}
func (s *Service) waitRun(ctx context.Context, id string, w WaitPolicy, pollAfter time.Time) (*foundry.Run, error) {
	if !w.Enabled {
		return nil, nil
	}
	return s.awaitRun(ctx, "Wait", id, w.duration(), pollAfter)
}

// awaitRun polls a Run until Foundry reports a terminal state.
// OUTCOME_UNKNOWN is not terminal: Foundry keeps reconciling until the run deadline.
func (s *Service) awaitRun(ctx context.Context, step, id string, timeout time.Duration, pollAfter time.Time) (*foundry.Run, error) {
	r, err := s.observeRun(ctx, step, id, timeout, pollAfter)
	if err != nil {
		f := *fault.From(err)
		if f.Hint == "" {
			f.Hint = "Inspect the Run with conductor deployments runs get --run-id " + id
		}
		return nil, &f
	}
	if r.State != "SUCCEEDED" {
		return nil, runFailure(r, id)
	}

	return &r, nil
}
func runMessage(r foundry.Run) string {
	if c := r.RuntimeConfiguration; c != nil {
		return r.State + " (configuration " + c.ApplicationState + ", rollout " + c.RolloutState + ")"
	}
	if r.Progress == nil || r.Progress.Phase == "" {
		return r.State
	}
	return r.State + " (" + r.Progress.Phase + ")"
}
func (s *Service) accepted(ctx context.Context, identifier string, a foundry.Accepted, w WaitPolicy) (Accepted, error) {
	if a.RunID == "" || a.Subject.ID == "" || a.Subject.Kind != "DEPLOYMENT" {
		return Accepted{}, fault.New(1, "deployment acceptance omitted deployment or run identity")
	}
	r, err := s.waitRun(ctx, a.RunID, w, a.PollAfter)
	if err != nil {
		return Accepted{}, err
	}
	result := Accepted{Identifier: identifier, ID: a.Subject.ID, RunID: a.RunID, State: a.State, Run: r}
	if r != nil {
		result.State = r.State
	}
	return result, nil
}

// Lifecycle methods submit intent. Callers own any interactive confirmation.
func (s *Service) Delete(ctx context.Context, ref Selector, w WaitPolicy) (Accepted, error) {
	return s.mutate(ctx, ref, w, s.API.RetireDeployment)
}

// DeleteResolved preserves the exact target that the user confirmed.
func (s *Service) DeleteResolved(ctx context.Context, identifier, id string, w WaitPolicy) (Accepted, error) {
	a, err := s.API.RetireDeployment(ctx, id)
	if err != nil {
		return Accepted{}, err
	}
	return s.accepted(ctx, identifier, a, w)
}
func (s *Service) Start(ctx context.Context, ref Selector, w WaitPolicy) (Accepted, error) {
	return s.mutate(ctx, ref, w, s.API.StartDeployment)
}
func (s *Service) Stop(ctx context.Context, ref Selector, w WaitPolicy) (Accepted, error) {
	return s.mutate(ctx, ref, w, s.API.StopDeployment)
}
func (s *Service) Scale(ctx context.Context, ref Selector, replicas uint32, w WaitPolicy) (Accepted, error) {
	return s.mutate(ctx, ref, w, func(ctx context.Context, id string) (foundry.Accepted, error) {
		return s.API.ScaleDeployment(ctx, id, replicas)
	})
}
func (s *Service) Rollback(ctx context.Context, ref Selector, version uint32, w WaitPolicy) (Accepted, error) {
	return s.mutate(ctx, ref, w, func(ctx context.Context, id string) (foundry.Accepted, error) {
		return s.API.RollbackDeployment(ctx, id, version)
	})
}
func (s *Service) ResumeSnapshot(ctx context.Context, ref Selector, name string, w WaitPolicy) (Accepted, error) {
	return s.mutate(ctx, ref, w, func(ctx context.Context, id string) (foundry.Accepted, error) {
		return s.API.ResumeSnapshot(ctx, id, name)
	})
}
func (s *Service) mutate(ctx context.Context, ref Selector, w WaitPolicy, submit func(context.Context, string) (foundry.Accepted, error)) (Accepted, error) {
	id, err := s.Resolve(ctx, ref)
	if err != nil {
		return Accepted{}, err
	}
	a, err := submit(ctx, id)
	if err != nil {
		return Accepted{}, err
	}
	return s.accepted(ctx, ref.String(), a, w)
}
func ParseTags(values []string) (map[string]string, error) {
	tags := map[string]string{}
	for _, value := range values {
		k, v, ok := strings.Cut(value, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fault.New(2, "expected non-empty tag key=value")
		}
		tags[k] = v
	}
	return tags, nil
}
func (s *Service) Tags(ctx context.Context, ref Selector) (map[string]string, error) {
	id, err := s.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	return s.API.GetTags(ctx, id)
}
func (s *Service) AddTags(ctx context.Context, ref Selector, tags map[string]string) (map[string]string, error) {
	id, err := s.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	return s.API.AddTags(ctx, id, tags)
}
func (s *Service) DeleteTags(ctx context.Context, ref Selector, keys []string) (map[string]string, error) {
	id, err := s.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	return s.API.DeleteTags(ctx, id, keys)
}
func (s *Service) Versions(ctx context.Context, ref Selector) ([]Version, error) {
	id, err := s.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	items, err := s.API.ListRevisions(ctx, id)
	if err != nil {
		return nil, err
	}
	d, err := s.API.GetDeployment(ctx, id)
	if err != nil {
		return nil, err
	}
	result := []Version{}
	for _, item := range items {
		result = append(result, version(item, d.Observed.ActiveRevisionID))
	}
	return result, nil
}
func (s *Service) Snapshots(ctx context.Context, ref Selector) ([]Snapshot, error) {
	id, err := s.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	return s.API.ListSnapshots(ctx, id)
}
func (s *Service) TakeSnapshot(ctx context.Context, ref Selector, name string, w WaitPolicy) (SnapshotTaken, error) {
	id, err := s.Resolve(ctx, ref)
	if err != nil {
		return SnapshotTaken{}, err
	}
	accepted, err := s.API.TakeSnapshot(ctx, id, name)
	result := SnapshotTaken{Identifier: ref.String(), ID: id, Snapshot: accepted.Snapshot, RunID: accepted.RunID}
	if err != nil {
		return result, err
	}
	result.Run, err = s.waitRun(ctx, result.RunID, w, time.Time{})
	return result, err
}

func (s *Service) observeRun(ctx context.Context, step, id string, timeout time.Duration, pollAfter time.Time) (foundry.Run, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	s.emit(step, "Run "+id+": waiting for status")
	last := ""
	delay := 500 * time.Millisecond
	var run foundry.Run
	for {
		if err := foundry.Pause(ctx, max(0, time.Until(pollAfter))); err != nil {
			return run, err
		}
		var err error
		run, err = s.run(ctx, id)
		if err != nil {
			return run, err
		}
		if message := runMessage(run); message != last {
			last = message
			s.emit(step, message)
		}
		if run.State == "SUCCEEDED" || run.State == "FAILED" || run.State == "CANCELLED" {
			return run, nil
		}
		pollAfter = run.PollAfter
		if pollAfter.IsZero() {
			pollAfter = time.Now().Add(delay)
		}
		delay = min(delay*3/2, 5*time.Second)
	}
}

func runFailure(r foundry.Run, id string) error {
	f := fault.New(8, "run "+id+": "+r.State)
	if c := r.RuntimeConfiguration; c != nil {
		f.Message += " (configuration " + c.ApplicationState + ", rollout " + c.RolloutState + ")"
		f.Hint = "Configuration may remain applied. Inspect the Run with conductor deployments runs get --run-id " + id
	}
	if r.Error != nil {
		f.Message += ": " + r.Error.Message
		f.Code = r.Error.Code
		f.Category = r.Error.Category
		f.Retryable = r.Error.Retryable
		f.TraceID = r.Error.CorrelationID
	}
	return f
}
