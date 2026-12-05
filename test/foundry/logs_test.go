//go:build integration

package integration

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestDeploymentLogs(t *testing.T) {
	endpoint := wiremock(t)
	binary := buildBinary(t)
	env := binaryEnv(t, endpoint)
	for _, tc := range []struct {
		flags       []string
		exit, count int
	}{
		{nil, 0, 2}, {[]string{"--tail", "100"}, 0, 2}, {[]string{"--tail", "0"}, 0, 0}, {[]string{"--tail", "0", "-f"}, 5, 2},
	} {
		args := append([]string{"logs", "--identifier", testutil.DeploymentID, "--json"}, tc.flags...)
		result := runBinary(t, binary, env, args)
		if result.code != tc.exit {
			t.Fatalf("%v: exit %d: %s", args, result.code, result.stderr)
		}
		lines := strings.FieldsFunc(result.stdout, func(r rune) bool { return r == '\n' })
		if len(lines) != tc.count {
			t.Fatalf("records %d: %s", len(lines), result.stdout)
		}
		for _, line := range lines {
			var item foundry.LogRecord
			if json.Unmarshal([]byte(line), &item) != nil || item.Type != "log" {
				t.Fatal(line)
			}
		}
		if tc.exit == 5 && (strings.Contains(result.stderr, "LOG_GAP") || !strings.Contains(result.stderr, "Run the command again")) {
			t.Fatal(result.stderr)
		}
	}
}
