package core

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/google/uuid"
)

type Service struct {
	API        *foundry.Client
	Connection config.Connection
	Events     EventSink
	nameIDs    map[string][]string
}

func (s *Service) emit(step, message string) { s.publish(Event{Step: step, Message: message}) }
func (s *Service) publish(e Event) {
	if s.Events != nil {
		s.Events(e)
	}
}

// Sandboxes are deployments that have not been deleted, optionally scoped to a workspace.
func (s *Service) listSandboxes(ctx context.Context, filter foundry.DeploymentFilter) ([]Sandbox, error) {
	var workspaceID string
	if s.Connection.Target != "" {
		var err error
		workspaceID, err = s.resolveTarget(ctx)
		if err != nil {
			return nil, err
		}
	}
	items, err := s.API.ListDeployments(ctx, filter)
	if err != nil {
		return nil, err
	}
	result := []Sandbox{}
	for _, d := range items {
		if (workspaceID == "" || d.WorkspaceID == workspaceID) && d.DesiredState != "DELETED" {
			result = append(result, sandbox(d))
		}
	}
	return result, nil
}

// Selector addresses a sandbox by exactly one name or UUID.
type Selector struct {
	Name string
	ID   string
}

func (r Selector) String() string {
	if r.ID != "" {
		return r.ID
	}
	return r.Name
}

func (r Selector) Validate() error {
	if r.ID != "" && r.Name != "" {
		return fault.New(2, "supply either --name or --identifier, not both")
	}
	if r.ID != "" {
		if _, err := uuid.Parse(r.ID); err != nil {
			return fault.New(2, "--identifier must be a UUID; use --name for a sandbox name")
		}
		return nil
	}
	return ValidateName(r.Name)
}

func (s *Service) Resolve(ctx context.Context, ref Selector) (string, error) {
	if err := ref.Validate(); err != nil {
		return "", err
	}
	if ref.ID != "" {
		id, _ := uuid.Parse(ref.ID)
		return id.String(), nil
	}
	s.emit("Resolve", ref.Name)
	index := s.nameIDs
	if index == nil {
		items, err := s.listSandboxes(ctx, foundry.DeploymentFilter{Name: foundry.LiteralNamePattern(ref.Name)})
		if err != nil {
			return "", err
		}
		index = makeIndex(items)
	}
	ids := index[ref.Name]
	switch len(ids) {
	case 0:
		return "", fault.New(3, "not found: "+ref.Name)
	case 1:
		return ids[0], nil
	default:
		return "", fault.New(4, fmt.Sprintf("ambiguous name %q: %s", ref.Name, strings.Join(ids, ", ")))
	}
}
func makeIndex(items []Sandbox) map[string][]string {
	index := map[string][]string{}
	for _, item := range items {
		index[item.Identifier] = append(index[item.Identifier], item.ID)
	}
	return index
}
func (s *Service) ForBatch(ctx context.Context, refs []Selector) (*Service, error) {
	batch := *s
	batch.nameIDs = make(map[string][]string)
	for _, ref := range refs {
		if ref.Name == "" || ref.Validate() != nil {
			continue
		}
		if _, exists := batch.nameIDs[ref.Name]; exists {
			continue
		}
		items, err := s.listSandboxes(ctx, foundry.DeploymentFilter{Name: foundry.LiteralNamePattern(ref.Name)})
		if err != nil {
			return nil, err
		}
		batch.nameIDs[ref.Name] = makeIndex(items)[ref.Name]
	}
	return &batch, nil
}
func ValidateName(name string) error {
	if strings.TrimSpace(name) == "" || len(utf16.Encode([]rune(name))) > 200 {
		return fault.New(2, "name must contain 1..200 UTF-16 code units")
	}
	return nil
}

func (s *Service) Get(ctx context.Context, ref Selector, n uint32) (Detail, error) {
	id, err := s.Resolve(ctx, ref)
	if err != nil {
		return Detail{}, err
	}
	d, err := s.API.GetDeployment(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	runs, err := s.API.ListRuns(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	slices.SortStableFunc(runs, foundry.CompareRuns)
	result := Detail{Sandbox: sandbox(d), Runs: normalizeRuns(runs)}
	if n > 0 {
		r, err := s.API.GetRevision(ctx, id, n)
		if err != nil {
			return result, err
		}
		v := version(r, d.Observed.ActiveRevisionID)
		result.Version = &v
	}
	return result, nil
}
func normalizeRuns(runs []foundry.Run) []foundry.Run {
	if runs == nil {
		return []foundry.Run{}
	}
	for i := range runs {
		if runs[i].Stages == nil {
			runs[i].Stages = []foundry.Stage{}
		}
	}
	return runs
}

func (s *Service) Status(ctx context.Context, ref Selector) (Status, error) {
	id, err := s.Resolve(ctx, ref)
	if err != nil {
		return Status{}, err
	}
	d, err := s.API.GetDeployment(ctx, id)
	if err != nil {
		return Status{}, err
	}
	return Status{Sandbox: sandbox(d), LatestRun: d.LatestRun}, nil
}
