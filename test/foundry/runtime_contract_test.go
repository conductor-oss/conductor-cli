//go:build integration

package integration

import (
	"fmt"
	"maps"
	"slices"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func (c *contractCLI) checkRuntime(id string) {
	c.t.Helper()
	var previousArgs []string
	var previousResources map[string]string
	for i, step := range []struct {
		flags []string
		env   map[string]string
	}{
		{[]string{"--env", "FOUNDRY_CLI_TEST_A=first", "--env", "FOUNDRY_CLI_TEST_B=second"}, map[string]string{"FOUNDRY_CLI_TEST_A": "first", "FOUNDRY_CLI_TEST_B": "second"}},
		{[]string{"--env", "FOUNDRY_CLI_TEST_A=replaced"}, map[string]string{"FOUNDRY_CLI_TEST_A": "replaced"}},
		{[]string{"--clear-env"}, map[string]string{}},
	} {
		var receipt core.Accepted
		c.mustRunMutation(&receipt, append([]string{"runtime", "apply", "--identifier", id, "--wait"}, step.flags...)...)
		applied := c.checkRuntimeResult(receipt, step.env)
		if i > 0 && !slices.Equal(previousArgs, *applied.Args) {
			c.t.Fatal("omitted args were modified")
		}
		if i > 0 && !maps.Equal(previousResources, applied.Resources) {
			c.t.Fatal("omitted CPU/memory settings were modified")
		}
		previousArgs = *applied.Args
		previousResources = applied.Resources
	}
}

func (c *contractCLI) checkRuntimeResult(receipt core.Accepted, env map[string]string) *foundry.RuntimeOverrides {
	c.t.Helper()
	if receipt.Run == nil || receipt.Run.State != "SUCCEEDED" || receipt.Run.RuntimeConfiguration == nil {
		c.t.Fatalf("missing configuration result: %+v", receipt)
	}
	status := receipt.Run.RuntimeConfiguration
	if status.ApplicationState != "APPLIED" || status.RolloutState != "SUCCEEDED" || status.Applied == nil {
		c.t.Fatalf("configuration not rolled out: %+v", status)
	}
	if status.Applied.Env == nil || !maps.Equal(*status.Applied.Env, env) {
		c.t.Fatalf("environment was not replaced: %+v", status.Applied)
	}
	if status.Applied.Args == nil {
		c.t.Fatal("missing applied args")
	}
	checkResourceEnvelope(c.t, status.Applied.Resources)
	if status.Applied.Replicas == nil || *status.Applied.Replicas < 1 {
		c.t.Fatal("missing applied replica count")
	}
	return status.Applied
}

func (f *wiremockFixture) runtime() {
	for i, env := range []map[string]string{
		{"FOUNDRY_CLI_TEST_A": "first", "FOUNDRY_CLI_TEST_B": "second"},
		{"FOUNDRY_CLI_TEST_A": "replaced"},
		{},
	} {
		request := f.request("POST", foundryurl.Paths().ConfigureDeployment(testutil.DeploymentID).EscapedPath())
		request["bodyPatterns"] = []any{map[string]any{"equalToJson": map[string]any{"env": env}}}
		f.rejectBusyOnce(request)
		id := fmt.Sprintf("0199a013-0001-7000-8000-%012d", 800+i)
		accepted := fixtureObject(f.t, "start-accepted")
		accepted["runId"], accepted["statusUrl"] = id, foundryurl.Paths().Run(id).EscapedPath()
		f.stub(request, 202, accepted, "", "", 2)
		result := fixtureObject(f.t, "start-run")
		result["runId"], result["action"] = id, "CONFIGURE_DEPLOYMENT"
		overrides := map[string]any{"args": []string{}, "env": env, "replicas": 1, "resources": fixtureObject(f.t, "resource-envelope")}
		result["runtimeConfiguration"] = map[string]any{
			"requested": map[string]any{"env": env}, "resolved": overrides, "applied": overrides,
			"applicationState": "APPLIED", "rolloutState": "SUCCEEDED", "desiredReplicas": 1, "updatedReplicas": 1, "readyReplicas": 1, "availableReplicas": 1, "totalReplicas": 1,
		}
		f.polling(result)
	}
}
