// Package core exposes cancellable operations with explicit inputs and typed results.
// It never reads environment variables, prompts, or writes terminal output.
package core

import (
	"strconv"
	"strings"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

type Sandbox struct {
	Identifier          string                       `json:"identifier"`
	ID                  string                       `json:"id"`
	Workspace           string                       `json:"workspace"`
	Kind                string                       `json:"kind"`
	Artifact            string                       `json:"artifact"`
	CreatedAt           time.Time                    `json:"createdAt"`
	Tags                map[string]string            `json:"tags"`
	State               string                       `json:"state,omitempty"`
	LatestRun           *foundry.RunSummary          `json:"latestRun"`
	DesiredState        string                       `json:"desiredState"`
	ActiveArtifactID    string                       `json:"activeArtifactId,omitempty"`
	Resources           []foundry.DeploymentResource `json:"resources,omitempty"`
	ResourcesStatus     string                       `json:"resourcesStatus,omitempty"`
	ResourcesObservedAt string                       `json:"resourcesObservedAt,omitempty"`
}

func sandbox(d foundry.Deployment) Sandbox {
	return Sandbox{LatestRun: d.LatestRun, Resources: d.Resources, ResourcesStatus: d.ResourcesStatus, ResourcesObservedAt: d.ResourcesObservedAt, Identifier: d.Name, ID: d.ID, Workspace: d.WorkspaceID, Kind: d.Kind, Artifact: d.DesiredArtifactID, CreatedAt: d.Audit.CreatedAt, Tags: map[string]string{}, State: d.Observed.State, DesiredState: d.DesiredState, ActiveArtifactID: d.Observed.ActiveArtifactID}
}

type Version struct {
	Version        uint32    `json:"version"`
	Active         bool      `json:"active"`
	Artifact       string    `json:"artifact"`
	ImageReference string    `json:"imageReference"`
	CreatedAt      time.Time `json:"createdAt"`
}

func version(r foundry.Revision, activeID string) Version {
	n, _ := strconv.ParseUint(strings.TrimPrefix(r.Revision, "v"), 10, 32)
	return Version{uint32(n), r.ID == activeID, r.ArtifactID, r.ImageReference, r.CreatedAt}
}

type Detail struct {
	Sandbox Sandbox       `json:"sandbox"`
	Runs    []foundry.Run `json:"runs"`
	Version *Version      `json:"version,omitempty"`
}
type Instance = foundry.Instance
type Status struct {
	Sandbox   Sandbox             `json:"sandbox"`
	LatestRun *foundry.RunSummary `json:"latestRun"`
	Instances []Instance          `json:"instances"`
}
type Image struct {
	ArtifactID string `json:"artifactId"`
	ImageRef   string `json:"imageRef"`
	Digest     string `json:"digest"`
}
type Accepted struct {
	Identifier string       `json:"identifier"`
	ID         string       `json:"id"`
	RunID      string       `json:"runId"`
	State      string       `json:"state"`
	Run        *foundry.Run `json:"run,omitempty"`
}
type Created struct {
	Accepted
	Image Image `json:"image"`
}
type Snapshot = foundry.Snapshot
type SnapshotTaken struct {
	Identifier string       `json:"identifier"`
	ID         string       `json:"id"`
	Snapshot   Snapshot     `json:"snapshot"`
	RunID      string       `json:"runId"`
	Run        *foundry.Run `json:"run"`
}
type UploadedArtifact struct {
	UploadID  string `json:"uploadId"`
	FileName  string `json:"fileName"`
	SizeBytes int64  `json:"sizeBytes"`
	SHA256    string `json:"sha256"`
}
type Event struct {
	Step, Message string
	Done, Total   int64
}

// EventSink may be called concurrently. Implementations must not block operations.
type EventSink func(Event)
type WaitPolicy struct {
	Enabled bool
	Timeout time.Duration
}

func (w WaitPolicy) duration() time.Duration {
	if w.Timeout > 0 {
		return w.Timeout
	}
	return 10 * time.Minute
}
