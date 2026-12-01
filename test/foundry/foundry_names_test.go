//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

func (c *contractCLI) checkDeploymentNames(created core.Created) {
	c.t.Helper()
	client := c.directClient()
	deployment, err := client.GetDeployment(c.t.Context(), created.ID)
	if err != nil {
		c.t.Fatal(err)
	}
	for _, name := range []string{"Uppercase", "with_underscore", "with.dot", "with space", "-leading", "trailing-", strings.Repeat("a", 64)} {
		c.t.Run("invalid_name/"+name, func(t *testing.T) {
			accepted, err := client.CreateDeployment(t.Context(), foundry.CreateDeploymentRequest{
				Name: name, Kind: "WORKER", ArtifactID: created.Image.ArtifactID,
				WorkspaceID:   deployment.WorkspaceID,
				Configuration: foundry.DeploymentConfiguration{TaskDefNames: []string{"conductor_foundry_integration"}},
			})
			if err == nil {
				t.Cleanup(func() {
					if _, cleanupErr := c.runMutation("delete", "--identifier", accepted.Subject.ID, "--yes", "--wait"); cleanupErr != nil {
						t.Errorf("cleanup unexpected deployment: %v", cleanupErr)
					}
				})
				t.Fatal("invalid deployment name was accepted")
			}
			failure := fault.From(err)
			if failure.Exit != 2 || failure.Status != 400 || failure.Code != "INVALID_REQUEST" || !strings.Contains(failure.Message, "name: must be 1 to 63 characters") {
				t.Fatalf("name validation contract changed: %v", err)
			}
		})
	}
}
