//go:build integration

package integration

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func (c *contractCLI) checkResourceSnapshot(item core.Sandbox) {
	c.t.Helper()
	if item.ResourcesStatus == "UNKNOWN" && (len(item.Resources) != 0 || item.ResourcesObservedAt != "") {
		c.t.Fatalf("unknown snapshot contains stale resources: %+v", item)
	}
}

func (c *contractCLI) checkResourceAPI(id, name string, count int) {
	c.t.Helper()
	token := c.directToken()
	client := &http.Client{Timeout: time.Minute}
	defer client.CloseIdleConnections()
	endpoints := testutil.Foundry(c.t, c.routes.url)
	for _, path := range []*url.URL{endpoints.Deployments(), endpoints.Deployment(id)} {
		for _, option := range []string{"", "false", "true"} {
			query := url.Values{foundryurl.QueryName: {name}}
			if option != "" {
				query.Set(foundryurl.QueryWithResources, option)
			}
			req, err := http.NewRequestWithContext(c.t.Context(), http.MethodGet, urlutil.WithQuery(path, query).String(), nil)
			if err != nil {
				c.t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+token)
			deployment := readResourceResponse(c.t, client, req)
			if path.Path == endpoints.Deployments().Path {
				var items []map[string]json.RawMessage
				if err := json.Unmarshal(deployment["items"], &items); err != nil || len(items) != 1 {
					c.t.Fatalf("deployment page: %s: %v", deployment["items"], err)
				}
				deployment = items[0]
			}
			checkDeploymentIntent(c.t, deployment)
			c.checkDeploymentResourceFields(deployment, option == "true", count)
		}
	}
}

func (c *contractCLI) checkDeploymentResourceFields(deployment map[string]json.RawMessage, included bool, count int) {
	c.t.Helper()
	if !included {
		for _, key := range []string{"resources", "resourcesStatus", "resourcesObservedAt"} {
			if _, exists := deployment[key]; exists {
				c.t.Errorf("resource read without inclusion returned %s", key)
			}
		}
		return
	}
	var resources []foundry.DeploymentResource
	if err := json.Unmarshal(deployment["resources"], &resources); err != nil || resources == nil || len(resources) != count {
		c.t.Fatalf("resources: %s: %v", deployment["resources"], err)
	}
	c.checkPodResources(resources)
	var raw []struct {
		Resources map[string]string `json:"resources"`
	}
	if err := json.Unmarshal(deployment["resources"], &raw); err != nil {
		c.t.Fatal(err)
	}
	for _, resource := range raw {
		checkResourceEnvelope(c.t, resource.Resources)
	}
	if string(deployment["resourcesStatus"]) != `"COMPLETE"` || deployment["resourcesObservedAt"] == nil {
		c.t.Fatalf("incomplete resource snapshot: %v", deployment)
	}
}

func checkResourceEnvelope(t *testing.T, resources map[string]string) {
	t.Helper()
	for _, field := range []string{"cpuRequest", "cpuLimit", "memoryRequest", "memoryLimit"} {
		if resources[field] == "" {
			t.Errorf("resource envelope omitted %s: %v", field, resources)
		}
	}
}

func checkDeploymentIntent(t *testing.T, deployment map[string]json.RawMessage) {
	t.Helper()
	if deployment["intentVersion"] == nil || deployment["generation"] != nil {
		t.Fatalf("unexpected deployment intent fields: %v", deployment)
	}
	var observed map[string]json.RawMessage
	if err := json.Unmarshal(deployment["observed"], &observed); err != nil || observed["observedIntentVersion"] == nil || observed["observedGeneration"] != nil {
		t.Fatalf("unexpected observation intent fields: %s: %v", deployment["observed"], err)
	}
}

func readResourceResponse(t *testing.T, client *http.Client, req *http.Request) map[string]json.RawMessage {
	t.Helper()
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("%s: HTTP %d", req.URL, response.StatusCode)
	}
	var value map[string]json.RawMessage
	if err := json.NewDecoder(response.Body).Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}
