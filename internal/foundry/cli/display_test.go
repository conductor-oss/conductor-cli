package cli

import (
	"bytes"
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestEarlyErrorDisplaySettings(t *testing.T) {
	for _, tc := range []struct {
		flags        []string
		env          map[string]string
		ascii, color bool
	}{
		{nil, nil, false, false},
		{nil, map[string]string{"FOUNDRY_ASCII": "true", "FOUNDRY_COLOR": "always"}, true, true},
		{[]string{"--ascii=false", "--color=never"}, map[string]string{"FOUNDRY_ASCII": "true", "FOUNDRY_COLOR": "always"}, false, false},
	} {
		env := map[string]string{"FOUNDRY_CONFIG": testutil.Config(t, "foundry:\n  display:\n    ascii: false\n    color: 'never'\n"), "LANG": "C"}
		maps.Copy(env, tc.env)
		var out, stderr bytes.Buffer
		args := append([]string{"list", "--bogus"}, tc.flags...)
		a := &app{env: env, streams: Streams{Out: &out, Err: &stderr, Width: 100, ErrWidth: 50}}
		root := a.command()
		root.SetArgs(args)
		cmd, err := root.ExecuteContextC(t.Context())
		if err == nil {
			t.Fatal("accepted bogus flag")
		}
		a.resolveErrorDisplay(cmd, args)
		if a.mode.ASCII != tc.ascii || a.mode.Err.Color != tc.color || a.mode.Err.Width != 50 {
			t.Fatalf("early error display: %+v", a.mode)
		}
		code := Run(t.Context(), args, a.streams, env)
		if code != 2 || strings.HasPrefix(stderr.String(), "+") != tc.ascii {
			t.Fatalf("exit=%d stderr=%q", code, stderr.String())
		}
	}
}

func TestErrorFlagRecoveryRespectsValues(t *testing.T) {
	for _, tc := range []struct {
		flags []string
		csv   bool
	}{
		{[]string{"--csv"}, true}, {[]string{"--csv=true"}, true},
		{[]string{"--csv=false"}, false}, {[]string{"--csv", "--csv=false"}, false},
		{[]string{"--name", "--csv"}, false}, {[]string{"-n", "--csv"}, false},
		{[]string{"--format", "--csv"}, false}, {[]string{"-f", "--csv"}, false},
		{[]string{"--", "--csv"}, false},
	} {
		code, _, stderr := invoke(t, "invalid", append([]string{"list", "--bogus"}, tc.flags...), "")
		if code != 2 || strings.HasPrefix(stderr, "ERROR,") != tc.csv {
			t.Fatalf("%v: exit %d stderr %q", tc.flags, code, stderr)
		}
	}
}

func TestLocalCommandsWarnAboutBrokenConfig(t *testing.T) {
	env := map[string]string{"FOUNDRY_CONFIG": testutil.Config(t, "foundry:\n  display:\n    ascii: tru\n")}
	for _, args := range [][]string{
		{"--version"},
	} {
		for _, flags := range [][]string{nil, {"--json"}, {"--csv"}, {"--format", "{{.}}"}} {
			_, stderr := expectCommand(t, append(append([]string{}, args...), flags...), env, 0)
			if !strings.Contains(stderr, "Ignoring configuration") {
				t.Fatal("configuration failure was silent", stderr)
			}
			if len(flags) > 0 && flags[0] == "--json" && !json.Valid([]byte(stderr)) {
				t.Fatal("invalid JSON warning", stderr)
			}
		}
	}
}
