// Package testurl defines URLs for test servers and fixture namespaces.
package testurl

import (
	"net/url"

	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

const (
	proxySegment        = "proxy"
	contractSegment     = "contract"
	workspaceSegment    = "workspace"
	workerAuthSegment   = "worker-auth"
	busySegment         = "busy"
	storageSegment      = "storage"
	uploadSegment       = "upload"
	bucketSegment       = "bucket"
	archiveSegment      = "app.zip"
	staleSegment        = "stale"
	freshSegment        = "fresh"
	storageHost         = "storage.example"
	encodedProxySegment = "team/one"
)

const (
	FoundryHost           = "foundry.example"
	OtherHost             = "other.example"
	ConductorHost         = "conductor"
	InvalidHost           = "invalid.example"
	ExampleHost           = "example.com"
	UnreachableHost       = "127.0.0.1:1"
	Localhost             = "localhost:8080"
	OtherIssuerHost       = "other"
	UnknownHost           = "unknown.example"
	EnvironmentHost       = "env"
	FlagHost              = "flag"
	ElsewhereHost         = "elsewhere"
	QuerySecret           = "secret"
	QuerySignature        = "sig"
	QueryAWSSignature     = "X-Amz-Signature"
	QueryAWSCredential    = "X-Amz-Credential" //nolint:gosec // G101: query parameter name, not a credential value.
	QueryGCSSignature     = "X-Goog-Signature"
	QueryWithoutResources = "withoutResources"
	QueryRedirectURI      = "redirect_uri"
)

// Endpoints constructs fixture URLs under a test server or fixture prefix.
// Its zero value constructs absolute paths.
type Endpoints struct {
	root url.URL
}

func Paths() Endpoints { return Endpoints{} }

func StorageOrigin() *url.URL { return urlutil.Origin(urlutil.HTTPS, storageHost) }

// New accepts either a server URL or a fixture path prefix.
func New(root url.URL) Endpoints { return Endpoints{root: root} }

func (e Endpoints) Proxy() *url.URL { return urlutil.Join(e.root, proxySegment) }

func (e Endpoints) EncodedProxy() *url.URL { return urlutil.Join(e.root, encodedProxySegment) }

func (e Endpoints) Contract(id string) *url.URL {
	return urlutil.Join(e.root, contractSegment, id)
}

func (e Endpoints) Workspace(id string) *url.URL {
	return urlutil.Join(e.root, workspaceSegment, id)
}

func (e Endpoints) WorkerAuth(id string) *url.URL {
	return urlutil.Join(e.root, workerAuthSegment, id)
}

func (e Endpoints) Busy(id string) *url.URL { return urlutil.Join(e.root, busySegment, id) }

func (e Endpoints) Storage() *url.URL { return urlutil.Join(e.root, storageSegment) }

func (e Endpoints) Upload() *url.URL { return urlutil.Join(*e.Storage(), uploadSegment) }

func (e Endpoints) UploadTicket(id string) *url.URL { return urlutil.Join(*e.Upload(), id) }

func (e Endpoints) Archive() *url.URL { return urlutil.Join(e.root, bucketSegment, archiveSegment) }

func (e Endpoints) StaleUpload() *url.URL { return urlutil.Join(e.root, staleSegment) }

func (e Endpoints) FreshUpload() *url.URL { return urlutil.Join(e.root, freshSegment) }
