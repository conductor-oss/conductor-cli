package integration

import (
	"strings"
	"testing"
)

func isolatedBinaryEnv(t *testing.T, endpoint string) []string {
	t.Helper()
	home := t.TempDir()
	return append(binaryEnv(t, endpoint), "HOME="+home)
}

func requireCLIText(t *testing.T, output string, fragments ...string) {
	t.Helper()
	for _, fragment := range fragments {
		if !strings.Contains(output, fragment) {
			t.Fatalf("output missing %q:\n%s", fragment, output)
		}
	}
}

func TestBinarySetupGuidance(t *testing.T) {
	binary := buildBinary(t)
	env := isolatedBinaryEnv(t, "")
	for _, tc := range []struct {
		name string
		args []string
		code int
		want []string
	}{
		{"missing endpoint list", []string{"list"}, 2, []string{"Foundry endpoint is not configured", "--foundry-url", "FOUNDRY_URL", "conductor deployments login --help"}},
		{"missing endpoint status", []string{"status", "--name", "my-app"}, 2, []string{"Foundry endpoint is not configured", "conductor deployments login --help"}},
		{"missing identifier", []string{"status"}, 2, []string{"identifier", "conductor deployments status --help"}},
		{"missing login credentials", []string{"login"}, 5, []string{"FOUNDRY_TOKEN", "FOUNDRY_URL", "conductor deployments login --help"}},
		{"root help", []string{"--help"}, 0, []string{"conductor deployments login --help", "conductor deployments list"}},
		{"list help", []string{"list", "--help"}, 0, []string{"conductor-deployments-configuration(7)", "conductor deployments login --help"}},
		{"status help", []string{"status", "--help"}, 0, []string{"--name", "conductor deployments list", "conductor deployments login --help"}},
		{"login help", []string{"login", "--help"}, 0, []string{"FOUNDRY_URL", "FOUNDRY_URL", "FOUNDRY_TOKEN", "FOUNDRY_TOKEN", "conductor-deployments-configuration(7)", "conductor deployments identity show"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runBinary(t, binary, env, tc.args)
			if got.code != tc.code {
				t.Fatalf("exit %d, want %d: %s%s", got.code, tc.code, got.stdout, got.stderr)
			}
			requireCLIText(t, got.stdout+got.stderr, tc.want...)
		})
	}
}
