// Package foundryurl defines Foundry API and browser URLs.
package foundryurl

import (
	"net/url"
	"strings"

	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

const (
	apiSegment               = "api"
	apiVersion               = "v1"
	deploymentsSegment       = "deployments"
	startSegment             = "start"
	stopSegment              = "stop"
	scaleSegment             = "scale"
	configureSegment         = "configure"
	logsSegment              = "logs"
	upgradeSegment           = "upgrade"
	revisionsSegment         = "revisions"
	runsSegment              = "runs"
	cancelSegment            = "cancel"
	artifactsSegment         = "artifacts"
	generateUploadSegment    = "generate-upload-url"
	prepareSegment           = "prepare"
	workspacesSegment        = "workspaces"
	workspaceProfilesSegment = "workspace-profiles"
	usersSegment             = "users"
	meSegment                = "me"
	tokenSegment             = "token"
	cliSegment               = "cli"
	loginSegment             = "login"
	apiKeysSegment           = "api-keys"
	rotateSegment            = "rotate"
	secretsSegment           = "secrets"
	problemsSegment          = "problems"
	problemHost              = "foundry.example.com"
	exampleHost              = "foundry.example.com"
)

const (
	QueryAfter         = "after"
	QueryLimit         = "limit"
	QueryKind          = "kind"
	QueryName          = "name"
	QueryIgnoreCase    = "ignoreCase"
	QueryWithResources = "withResources"
	QueryResourceID    = "resourceId"
	QueryState         = "state"
	QueryCLI           = "cli"
	QueryFollow        = "follow"
	QueryTail          = "tail"
	QuerySince         = "since"
)

// Endpoints constructs URLs under a Foundry root, including any proxy prefix.
// Its zero value constructs absolute paths for handlers and response references.
type Endpoints struct {
	root url.URL
}

// Paths constructs routes without a server origin or proxy prefix.
func Paths() Endpoints { return Endpoints{} }

// New accepts a Foundry root or its unversioned API base.
func New(raw string) (Endpoints, error) {
	root, err := urlutil.ParseBase(raw)
	if err != nil {
		return Endpoints{}, err
	}
	root.RawPath = strings.TrimSuffix(root.EscapedPath(), urlutil.Join(url.URL{}, apiSegment).EscapedPath())
	root.Path, _ = url.PathUnescape(root.RawPath)
	return Endpoints{root: root}, nil
}

func (e Endpoints) Root() *url.URL {
	root := e.root
	return &root
}

// UnversionedAPI returns the unversioned base used in token issuers.
func (e Endpoints) UnversionedAPI() *url.URL { return urlutil.Join(e.root, apiSegment) }

// VersionedAPI returns the base of the current REST API.
func (e Endpoints) VersionedAPI() *url.URL { return urlutil.Join(*e.UnversionedAPI(), apiVersion) }

func (e Endpoints) Deployments() *url.URL {
	return urlutil.Join(*e.VersionedAPI(), deploymentsSegment)
}

func (e Endpoints) Deployment(id string) *url.URL {
	return urlutil.Join(*e.Deployments(), id)
}

func (e Endpoints) StartDeployment(id string) *url.URL {
	return urlutil.Join(*e.Deployment(id), startSegment)
}

func (e Endpoints) StopDeployment(id string) *url.URL {
	return urlutil.Join(*e.Deployment(id), stopSegment)
}

func (e Endpoints) ScaleDeployment(id string) *url.URL {
	return urlutil.Join(*e.Deployment(id), scaleSegment)
}

func (e Endpoints) ConfigureDeployment(id string) *url.URL {
	return urlutil.Join(*e.Deployment(id), configureSegment)
}

func (e Endpoints) DeploymentLogs(id string) *url.URL {
	return urlutil.Join(*e.Deployment(id), logsSegment)
}

func (e Endpoints) UpgradeDeployment(id string) *url.URL {
	return urlutil.Join(*e.Deployment(id), upgradeSegment)
}

func (e Endpoints) Revisions(deploymentID string) *url.URL {
	return urlutil.Join(*e.Deployment(deploymentID), revisionsSegment)
}

func (e Endpoints) Revision(deploymentID, revisionID string) *url.URL {
	return urlutil.Join(*e.Revisions(deploymentID), revisionID)
}

func (e Endpoints) Runs() *url.URL { return urlutil.Join(*e.VersionedAPI(), runsSegment) }

func (e Endpoints) Run(id string) *url.URL { return urlutil.Join(*e.Runs(), id) }

func (e Endpoints) CancelRun(id string) *url.URL {
	return urlutil.Join(*e.Run(id), cancelSegment)
}

func (e Endpoints) Artifacts() *url.URL { return urlutil.Join(*e.VersionedAPI(), artifactsSegment) }

func (e Endpoints) Artifact(id string) *url.URL { return urlutil.Join(*e.Artifacts(), id) }

func (e Endpoints) GenerateUploadURL() *url.URL {
	return urlutil.Join(*e.Artifacts(), generateUploadSegment)
}

func (e Endpoints) PrepareArtifact() *url.URL {
	return urlutil.Join(*e.Artifacts(), prepareSegment)
}

func (e Endpoints) Workspaces() *url.URL { return urlutil.Join(*e.VersionedAPI(), workspacesSegment) }

func (e Endpoints) Workspace(id string) *url.URL { return urlutil.Join(*e.Workspaces(), id) }

func (e Endpoints) WorkspaceProfiles() *url.URL {
	return urlutil.Join(*e.VersionedAPI(), workspaceProfilesSegment)
}

func (e Endpoints) CurrentUser() *url.URL {
	return urlutil.Join(*e.VersionedAPI(), usersSegment, meSegment)
}

func (e Endpoints) CLILogin() *url.URL {
	return urlutil.Join(*e.VersionedAPI(), usersSegment, cliSegment)
}

func (e Endpoints) CLIToken(id string) *url.URL {
	return urlutil.Join(*e.CLILogin(), id, tokenSegment)
}

// LoginApproval uses the origin's browser route, independent of the API proxy prefix.
func (e Endpoints) LoginApproval(id string) *url.URL {
	origin := url.URL{Scheme: e.root.Scheme, Host: e.root.Host}
	return urlutil.WithQuery(urlutil.Join(origin, usersSegment, loginSegment), url.Values{QueryCLI: {id}})
}

func (e Endpoints) APIKeys() *url.URL {
	return urlutil.Join(*e.VersionedAPI(), usersSegment, apiKeysSegment)
}

func (e Endpoints) APIKey(id string) *url.URL {
	return urlutil.Join(*e.APIKeys(), id)
}

func (e Endpoints) RotateAPIKey(id string) *url.URL {
	return urlutil.Join(*e.APIKey(id), rotateSegment)
}

func (e Endpoints) Secret(name string) *url.URL {
	return urlutil.Join(*e.VersionedAPI(), secretsSegment, name)
}

// Problem identifies a problem type independently of the configured server.
func Problem(code string) *url.URL {
	return urlutil.Join(url.URL{Scheme: urlutil.HTTPS, Host: problemHost}, problemsSegment, code)
}

// Example returns the documentation example origin.
func Example() *url.URL { return urlutil.Origin(urlutil.HTTPS, exampleHost) }
