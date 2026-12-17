package core

import (
	"context"
	"strings"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

type DeployRequest struct {
	Ingress      *foundry.IngressOptions
	Name         string
	Selector     Selector
	WorkerAuth   string
	TaskDefNames []string
	Source       ArchiveSource
	Tags         map[string]string
	Wait         WaitPolicy
}

func (s *Service) preflight(ctx context.Context, req DeployRequest, update bool) (string, error) {
	if update {
		return s.preflightUpdate(ctx, req.Selector)
	}
	if err := ValidateName(req.Name); err != nil {
		return "", err
	}
	if req.WorkerAuth != "" {
		if err := ValidateWorkerAuth(req.WorkerAuth); err != nil {
			return "", err
		}
	}
	if err := ValidateTaskDefNames(req.TaskDefNames, req.WorkerAuth); err != nil {
		return "", err
	}
	if strings.TrimSpace(s.Connection.Target) == "" && strings.TrimSpace(s.Connection.WorkspaceID) == "" {
		return "", fault.New(2, "workspace is required for deploy; set --target or FOUNDRY_TARGET to a workspace name or ID, or --workspace-id or FOUNDRY_WORKSPACE_ID to a workspace ID")
	}
	items, err := s.API.FindDeploymentsByName(ctx, req.Name)
	if err != nil {
		return "", err
	}
	for _, item := range items {
		if item.Name == req.Name {
			return "", fault.New(4, "name already exists: "+req.Name)
		}
	}
	if len(req.Tags) > 0 {
		return "", s.API.RequireTagWrites(ctx)
	}
	return "", nil
}
func (s *Service) preflightUpdate(ctx context.Context, ref Selector) (string, error) {
	id, err := s.Resolve(ctx, ref)
	if err != nil {
		return "", err
	}
	return id, s.API.RequireRevisionCreation(ctx, id)
}
func (s *Service) Create(ctx context.Context, req DeployRequest) (Created, error) {
	return s.deploy(ctx, req, false)
}
func (s *Service) Update(ctx context.Context, req DeployRequest) (Accepted, error) {
	result, err := s.deploy(ctx, req, true)
	return result.Accepted, err
}

func (s *Service) deploy(ctx context.Context, req DeployRequest, update bool) (Created, error) {
	label := req.Name
	if update {
		label = req.Selector.String()
	}
	s.emit("Prepare", label)
	id, err := s.preflight(ctx, req, update)
	if err != nil {
		return Created{}, err
	}
	workspaceID, err := s.resolveWorkspace(ctx)
	if err != nil {
		return Created{}, err
	}
	s.emit("Archive", req.Source.displayName())
	a, err := spool(ctx, req.Source)
	if err != nil {
		return Created{}, err
	}
	defer a.close()
	image, err := s.build(ctx, a, label, workspaceID, req.Wait)
	if err != nil {
		return Created{}, err
	}
	s.emit("Deploy", label)
	var accepted foundry.Accepted
	if update {
		accepted, err = s.API.UpgradeDeployment(ctx, id, image.ArtifactID)
	} else {
		accepted, err = s.submitDeployment(ctx, req, image, workspaceID)
	}
	if err != nil {
		return Created{}, err
	}
	result, err := s.accepted(ctx, label, accepted, req.Wait)
	return Created{Accepted: result, Image: image}, err
}
func (s *Service) submitDeployment(ctx context.Context, req DeployRequest, image Image, workspaceID string) (foundry.Accepted, error) {
	kind := "TOOL"
	workerAuth := ""
	if strings.EqualFold(req.WorkerAuth, "managed") {
		kind = "WORKER"
		workerAuth = "MANAGED"
	}
	return s.API.CreateDeployment(ctx, foundry.CreateDeploymentRequest{
		Name: req.Name, Kind: kind, ArtifactID: image.ArtifactID, WorkspaceID: workspaceID,
		Configuration: foundry.DeploymentConfiguration{
			Ingress:              req.Ingress,
			WorkerAuthentication: workerAuth,
			TaskDefNames:         req.TaskDefNames,
		},
	})
}

func ValidateTaskDefNames(names []string, workerAuth string) error {
	if len(names) == 0 && strings.EqualFold(workerAuth, "managed") {
		return fault.New(2, "--task-def-names requires at least one task definition name")
	}
	for _, name := range names {
		if strings.TrimSpace(name) == "" {
			return fault.New(2, "--task-def-names must not contain empty task definition names")
		}
	}
	return nil
}

func ValidateWorkerAuth(mode string) error {
	if !strings.EqualFold(mode, "managed") && !strings.EqualFold(mode, "none") {
		return fault.New(2, "--worker-auth must be managed or none")
	}
	return nil
}
