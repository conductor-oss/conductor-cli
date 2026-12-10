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

func (c *contractCLI) checkLongHistory() {
	c.t.Helper()
	c.t.Run("run_history_pagination", func(t *testing.T) {
		history := *c
		history.t = t
		var deployments []core.Sandbox
		history.mustRun(&deployments, "list")
		token := history.directToken()
		client := &http.Client{Timeout: time.Minute}
		t.Cleanup(client.CloseIdleConnections)
		for _, deployment := range deployments {
			if history.hasRunContinuation(client, token, deployment.ID) {
				history.verifyLongHistory(deployment.ID)
				return
			}
		}
		if history.settings["backend"] == "wiremock" {
			t.Fatal("WireMock history fixture was not discovered")
		}
		t.Skip("no accessible deployment has more than 100 runs; lifecycle coverage continues")
	})
}

func (c *contractCLI) hasRunContinuation(client *http.Client, token, id string) bool {
	c.t.Helper()
	query := url.Values{foundryurl.QueryResourceID: {id}, foundryurl.QueryLimit: {"100"}}
	req, err := http.NewRequestWithContext(c.t.Context(), http.MethodGet, urlutil.WithQuery(testutil.Foundry(c.t, c.routes.url).Runs(), query).String(), nil)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	response, err := client.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		c.t.Fatalf("discover run history for %s: HTTP %d", id, response.StatusCode)
	}
	var page foundry.Page[foundry.Run]
	if err := json.NewDecoder(response.Body).Decode(&page); err != nil {
		c.t.Fatal(err)
	}
	// Inspect one raw page independently of the client's pagination loop. A bug
	// that ignores nextCursor must fail verification, not silently skip coverage.
	return len(page.Items) == 100 && page.NextCursor != ""
}
