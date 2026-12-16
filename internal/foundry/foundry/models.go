package foundry

import "time"

type DeploymentConfiguration struct {
	Ingress              *IngressOptions `json:"ingress,omitempty"`
	DestinationName      string          `json:"destinationName,omitempty"`
	WorkerAuthentication string          `json:"workerAuthentication,omitempty"`
	TaskDefNames         []string        `json:"taskDefNames,omitempty"`
	Capacity             *CapacityPolicy `json:"capacity,omitempty"`
}

// IngressOptions explicitly enables public HTTP access or vetoes build-spec ingress.
type IngressOptions struct {
	Enabled bool `json:"enabled"`
	Port    int  `json:"port,omitempty"`
}
type CapacityPolicy struct {
	Mode         string `json:"mode"`
	MinInstances uint32 `json:"minInstances"`
	MaxInstances uint32 `json:"maxInstances"`
}
type Observation struct {
	State            string `json:"state"`
	ActiveRevisionID string `json:"activeRevisionId"`
	ActiveArtifactID string `json:"activeArtifactId"`
}
type DeploymentResource struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	State string `json:"state"`
}
type Deployment struct {
	LatestRun            *RunSummary             `json:"latestRun"`
	Resources            []DeploymentResource    `json:"resources,omitempty"`
	ResourcesStatus      string                  `json:"resourcesStatus,omitempty"`
	ResourcesObservedAt  string                  `json:"resourcesObservedAt,omitempty"`
	ID                   string                  `json:"id"`
	WorkspaceID          string                  `json:"workspaceId"`
	Name                 string                  `json:"name"`
	Kind                 string                  `json:"kind"`
	DesiredState         string                  `json:"desiredState"`
	DesiredArtifactID    string                  `json:"desiredArtifactId"`
	DesiredConfiguration DeploymentConfiguration `json:"desiredConfiguration"`
	Observed             Observation             `json:"observed"`
	Audit                struct {
		CreatedAt time.Time `json:"createdAt"`
	} `json:"audit"`
}
type Page[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"nextCursor"`
}
type ResourceReference struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	URL  string `json:"url"`
}
type APIError struct {
	Category      string `json:"category"`
	Retryable     bool   `json:"retryable"`
	Code          string `json:"code"`
	Message       string `json:"message"`
	CorrelationID string `json:"correlationId"`
}

// RunSummary is the latest execution reported by a deployment.
type RunSummary struct {
	RunID     string    `json:"runId"`
	Action    string    `json:"action"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	StatusURL string    `json:"statusUrl"`
}

// Run is the v1 Run contract.
type Run struct {
	RuntimeConfiguration  *RuntimeConfigurationStatus `json:"runtimeConfiguration,omitempty"`
	PollAfter             time.Time                   `json:"-"`
	RunID                 string                      `json:"runId"`
	Subject               ResourceReference           `json:"subject"`
	UpdatedAt             time.Time                   `json:"updatedAt"`
	CompletedAt           *time.Time                  `json:"completedAt"`
	DeadlineAt            *time.Time                  `json:"deadlineAt"`
	CancellationRequested bool                        `json:"cancellationRequested"`
	Result                *RunResult                  `json:"result,omitempty"`
	Action                string                      `json:"action"`
	State                 string                      `json:"state"`
	CreatedAt             time.Time                   `json:"createdAt"`
	Stages                []Stage                     `json:"stages"`
	Progress              *RunProgress                `json:"progress,omitempty"`
	Error                 *APIError                   `json:"error,omitempty"`
}
type RunResult struct {
	Resources []ResourceReference `json:"resources"`
}

type RunProgress struct {
	Phase   string `json:"phase"`
	Message string `json:"message"`
}
type Stage struct {
	StageID     string     `json:"stageId"`
	StatusURL   string     `json:"statusUrl"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	CompletedAt *time.Time `json:"completedAt"`
	DeadlineAt  *time.Time `json:"deadlineAt"`
	Error       *APIError  `json:"error,omitempty"`
	Action      string     `json:"action"`
	State       string     `json:"state"`
}
type Accepted struct {
	PollAfter time.Time         `json:"-"`
	RunID     string            `json:"runId"`
	State     string            `json:"state"`
	StatusURL string            `json:"statusUrl"`
	Subject   ResourceReference `json:"subject"`
}
type Revision struct {
	ID             string    `json:"id"`
	Revision       string    `json:"revision"`
	ArtifactID     string    `json:"artifactId"`
	ImageReference string    `json:"imageReference"`
	CreatedAt      time.Time `json:"createdAt"`
}
type Artifact struct {
	ID       string `json:"id"`
	State    string `json:"state"`
	Manifest struct {
		Kind           string `json:"kind"`
		ImageReference string `json:"imageReference"`
		Digest         string `json:"digest"`
	} `json:"manifest"`
}
type SignedURL struct {
	UploadURL     string            `json:"uploadUrl"`
	UploadHeaders map[string]string `json:"headers"`
	ExpiresAt     time.Time         `json:"expiresAt"`
}

func (s SignedURL) String() string   { return "signed upload [REDACTED]" }
func (s SignedURL) GoString() string { return s.String() }

type UploadTicket struct {
	SignedURL
	UploadID string `json:"uploadId"`
	Method   string `json:"method"`
}
type Instance struct {
	ID        string     `json:"id"`
	State     string     `json:"state"`
	StartedAt *time.Time `json:"startedAt"`
}
type Snapshot struct {
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}
type SnapshotAccepted struct {
	Snapshot Snapshot `json:"snapshot"`
	RunID    string   `json:"runId"`
}
