//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
	"github.com/conductor-oss/conductor-cli/internal/foundry/wiremockurl"
)

func wiremock(t *testing.T) string {
	t.Helper()
	if os.Getenv("FOUNDRY_INTEG_URL") != "" {
		t.Skip("WireMock fault/fixture tests are disabled in real Foundry mode")
	}
	if endpoint := os.Getenv("FOUNDRY_INTEG_WIREMOCK_URL"); endpoint != "" {
		return endpoint
	}
	root := filepath.Join(testutil.Root(), "fixtures/foundry")
	id := startWiremock(t, root)
	t.Cleanup(func() { command(t, "docker", "rm", "-f", id) })
	endpoint := urlutil.Origin(urlutil.HTTP, command(t, "docker", "port", id, "8080/tcp")).String()
	routes, err := wiremockurl.New(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: time.Second}
	for range 60 {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, routes.Health().String(), nil)
		if err != nil {
			t.Fatal(err)
		}
		r, err := client.Do(req)
		if err == nil {
			_ = r.Body.Close()
			if r.StatusCode == http.StatusOK {
				return endpoint
			}
		}
		time.Sleep(time.Second)
	}
	t.Fatal("WireMock did not start")
	return ""
}

func startWiremock(t *testing.T, root string) string {
	t.Helper()
	for range 3 {
		id := command(t, "docker", "create", "--rm", "-p", "127.0.0.1::8080", "-v", root+"/mappings:/home/wiremock/mappings:ro,z", "-v", root+"/__files:/home/wiremock/__files:ro,z", "wiremock/wiremock:3.13.2", "--global-response-templating")
		out, err := exec.CommandContext(t.Context(), "docker", "start", id).CombinedOutput()
		if err == nil {
			return id
		}
		removed, removeErr := exec.CommandContext(t.Context(), "docker", "rm", "-f", id).CombinedOutput()
		if removeErr != nil && !strings.Contains(string(removed), "No such container") {
			t.Fatalf("remove failed WireMock container %s: %v: %s", id, removeErr, removed)
		}
		if !strings.Contains(string(out), "address already in use") {
			t.Fatalf("start WireMock: %v: %s", err, out)
		}
		t.Log("Docker selected an occupied host port; retrying with a new container")
	}
	t.Fatal("Docker could not allocate a free WireMock host port after three attempts")
	return ""
}

type wiremockResponse struct {
	Status                 int               `json:"status"`
	Headers                map[string]string `json:"headers,omitempty"`
	Body                   string            `json:"body,omitempty"`
	FixedDelayMilliseconds int               `json:"fixedDelayMilliseconds,omitempty"`
}

func wiremockAdmin(t *testing.T, endpoint, method string, path *url.URL, body, result any) {
	t.Helper()
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	target, err := urlutil.AppendRoute(*testutil.URL(t, endpoint), path)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, target.String(), bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		t.Fatalf("WireMock %s %s: HTTP %d", method, path, resp.StatusCode)
	}
	if result != nil {
		if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
			t.Fatal(err)
		}
	}
}

// wiremockStub installs a mapping and removes it, along with the journal
// entries it matched, when the test ends. Every mapping must be scoped to a
// unique path prefix or bearer token so a shared WireMock instance
// (FOUNDRY_INTEG_WIREMOCK_URL) serves other callers unchanged.
func wiremockStub(t *testing.T, endpoint string, mapping map[string]any) {
	t.Helper()
	var created struct {
		ID string `json:"id"`
	}
	wiremockAdmin(t, endpoint, http.MethodPost, wiremockurl.Paths().Mappings(), mapping, &created)
	if created.ID == "" {
		t.Fatal("WireMock mapping has no ID")
	}
	t.Cleanup(func() {
		wiremockAdmin(t, endpoint, http.MethodDelete, wiremockurl.Paths().Mapping(created.ID), nil, nil)
		wiremockAdmin(t, endpoint, http.MethodPost, wiremockurl.Paths().RemoveRequests(), mapping["request"], nil)
	})
}

// wiremockOverride takes precedence over fixture mappings, which use priority 2 or lower.
func wiremockOverride(t *testing.T, endpoint, method, path, token string, response wiremockResponse) {
	t.Helper()
	wiremockStub(t, endpoint, map[string]any{
		"priority": 1,
		"request":  wiremockRequest(method, path, token),
		"response": response,
	})
}

// wiremockRequest matches the bearer token when one is given; signed storage
// uploads carry no token and use a unique path instead.
func wiremockRequest(method, path, token string) map[string]any {
	request := map[string]any{"method": method, "urlPath": path}
	if token != "" {
		request["headers"] = map[string]any{"Authorization": map[string]string{"equalTo": "Bearer " + token}}
	}
	return request
}

func wiremockRequestCount(t *testing.T, endpoint, method, path, token string) int {
	t.Helper()
	var found struct {
		Count int `json:"count"`
	}
	wiremockAdmin(t, endpoint, http.MethodPost, wiremockurl.Paths().CountRequests(), wiremockRequest(method, path, token), &found)
	return found.Count
}

func uniqueToken(t *testing.T) string {
	t.Helper()
	data := make([]byte, 8)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	return "wiremock-" + hex.EncodeToString(data)
}
