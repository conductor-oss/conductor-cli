package cli

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestBatchFailuresRenderOnce(t *testing.T) {
	server := testutil.NewServer(t)
	for _, format := range []string{"", "--csv", "--json"} {
		args := []string{"get", "--name", "-", "--no-progress"}
		if format != "" {
			args = append(args, format)
		}
		var out, stderr bytes.Buffer
		code := Run(t.Context(), args, Streams{In: strings.NewReader("missing-a\nmissing-b\nmissing-c\n"), Out: &out, Err: &stderr, ErrWidth: 64}, map[string]string{"FOUNDRY_URL": server.URL, "FOUNDRY_CONFIG": testutil.Config(t, "")})
		if code != 3 {
			t.Fatalf("exit %d: %s", code, stderr.String())
		}
		assertBatchFailures(t, format, &stderr)
	}
}

func assertBatchFailures(t *testing.T, format string, stderr *bytes.Buffer) {
	t.Helper()
	switch format {
	case "--csv":
		rows, err := csv.NewReader(stderr).ReadAll()
		if err != nil || len(rows) != 4 || rows[0][0] != "ERROR" {
			t.Fatalf("CSV batch errors: %v %v", rows, err)
		}
	case "--json":
		var failures []struct {
			Error fault.Error `json:"error"`
		}
		if err := json.Unmarshal(stderr.Bytes(), &failures); err != nil || len(failures) != 3 {
			t.Fatalf("JSON batch errors: %s %v", stderr.String(), err)
		}
	default:
		if strings.Count(stderr.String(), "ERROR") != 1 {
			t.Fatal("repeated error headers", stderr.String())
		}
		for line := range strings.SplitSeq(strings.TrimSuffix(stderr.String(), "\n"), "\n") {
			if len([]rune(line)) > 64 {
				t.Fatal("stderr width ignored", line)
			}
		}
	}
}
