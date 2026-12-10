//go:build integration

package integration

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/google/uuid"
)

type recordedRequest struct {
	method, path string
	status       int
	after        bool
}

// This proxy only observes backend responses. It does not replace handlers,
// rewrite payloads, or shorten pages. Never retain credentials or response bodies.
type requestRecorder struct {
	url      string
	mu       sync.Mutex
	requests []recordedRequest
}

func recordRequests(t *testing.T, endpoint string) *requestRecorder {
	t.Helper()
	return recordRequestsWithTransport(t, endpoint, nil)
}

func recordRequestsWithTransport(t *testing.T, endpoint string, transport http.RoundTripper) *requestRecorder {
	t.Helper()
	target, err := url.Parse(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	routes := &requestRecorder{}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = transport
	proxy.ModifyResponse = func(response *http.Response) error {
		routes.mu.Lock()
		defer routes.mu.Unlock()
		r := response.Request
		routes.requests = append(routes.requests, recordedRequest{r.Method, strings.TrimPrefix(r.URL.Path, strings.TrimRight(target.Path, "/")), response.StatusCode, r.URL.Query().Get(foundryurl.QueryAfter) != ""})
		return nil
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The backend can respond before the transport's request writer finishes.
		// Keep net/http from closing its request body while forwarding the response.
		if err := http.NewResponseController(w).EnableFullDuplex(); err != nil {
			t.Errorf("enable recording proxy full duplex: %v", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	routes.url = server.URL
	return routes
}

func (r *requestRecorder) snapshot() []recordedRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.requests)
}

func (r recordedRequest) route() string {
	parts := strings.Split(r.path, "/")
	for i, part := range parts {
		if _, err := uuid.Parse(part); err == nil {
			parts[i] = "{id}"
		}
	}
	return r.method + " " + strings.Join(parts, "/")
}

func (r *requestRecorder) assertNoWrites(t *testing.T, before int) {
	t.Helper()
	for _, request := range r.snapshot()[before:] {
		if request.method != http.MethodGet {
			t.Errorf("unsupported command sent a write: %s", request.route())
		}
	}
}

func (r *requestRecorder) assertNoRunReads(t *testing.T, before int) {
	t.Helper()
	for _, request := range r.snapshot()[before:] {
		if strings.HasPrefix(request.path, foundryurl.Paths().Runs().EscapedPath()) {
			t.Errorf("deployment read fetched runs: %s", request.route())
		}
	}
}

func (r *requestRecorder) assertCoverage(t *testing.T, discoverWorkspace bool) {
	t.Helper()
	counts := map[string]int{}
	for _, request := range r.snapshot() {
		if request.status >= 200 && request.status < 300 {
			counts[request.route()]++
		}
	}
	// Worker routes exercised by this lifecycle; authentication handoff and
	// unimplemented upgrade have separate contract coverage.
	routes := []string{
		"POST " + foundryurl.Paths().GenerateUploadURL().EscapedPath(),
		"POST " + foundryurl.Paths().PrepareArtifact().EscapedPath(),
		"GET " + foundryurl.Paths().Artifact("{id}").Path,
		"GET " + foundryurl.Paths().Deployments().EscapedPath(),
		"POST " + foundryurl.Paths().Deployments().EscapedPath(),
		"GET " + foundryurl.Paths().Deployment("{id}").Path,
		"DELETE " + foundryurl.Paths().Deployment("{id}").Path,
		"POST " + foundryurl.Paths().StartDeployment("{id}").Path,
		"POST " + foundryurl.Paths().StopDeployment("{id}").Path,
		"POST " + foundryurl.Paths().ScaleDeployment("{id}").Path,
		"GET " + foundryurl.Paths().Revisions("{id}").Path,
		"GET " + foundryurl.Paths().Runs().EscapedPath(),
		"GET " + foundryurl.Paths().Run("{id}").Path,
	}
	if discoverWorkspace {
		routes = append(routes, "GET "+foundryurl.Paths().Workspaces().EscapedPath())
	}
	for _, route := range routes {
		if counts[route] == 0 {
			t.Errorf("no successful backend response for %s", route)
		}
		t.Logf("backend endpoint %s: %d successful responses", route, counts[route])
	}
}
