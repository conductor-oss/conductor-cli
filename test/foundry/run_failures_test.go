//go:build integration

package integration

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestRunFailureDetails(t *testing.T) {
	endpoint, binary := wiremock(t), buildBinary(t)
	for _, fixture := range []string{"run-failed", "run-python-startup-failed", "run-quota-failed"} {
		body := testutil.Fixture(t, fixture)
		var run foundry.Run
		if err := json.Unmarshal(body, &run); err != nil || run.Error == nil {
			t.Fatalf("invalid failed Run fixture: %s (%v)", body, err)
		}
		for _, operation := range []string{"deploy", "monitor"} {
			for _, format := range []string{"table", "json", "csv"} {
				t.Run(fixture+"/"+operation+"/"+format, func(t *testing.T) {
					token := uniqueToken(t)
					wiremockOverride(t, endpoint, http.MethodGet, foundryurl.Paths().Run(testutil.RunID).EscapedPath(), token,
						wiremockResponse{Status: http.StatusOK, Headers: map[string]string{"Content-Type": "application/json"}, Body: string(body)})
					args := []string{"runs", "get", "--run-id", testutil.RunID, "--monitor"}
					if operation == "deploy" {
						args = []string{"deploy", "--wait", "--name", "new-demo", "--archive", filepath.Join(testutil.Root(), "fixtures/archive/app.zip"), "--task-def-names", "demo"}
					}
					args = append(args, "--ascii")
					if format != "table" {
						args = append(args, "--"+format)
					}
					got := runBinary(t, binary, append(tokenEnv(t, endpoint, token), "FOUNDRY_WORKSPACE_ID=workspace"), args)
					if got.code != 8 || got.stdout != "" {
						t.Fatalf("exit=%d stdout=%q stderr=%q", got.code, got.stdout, got.stderr)
					}
					assertRunError(t, format, got.stderr, *run.Error)
				})
			}
		}
	}
}

func assertRunError(t *testing.T, format, stderr string, expected foundry.APIError) {
	t.Helper()
	message := "run " + testutil.RunID + ": FAILED: " + expected.Message
	switch format {
	case "json":
		assertRunErrorJSON(t, stderr, message, expected)
	case "csv":
		rows, err := csv.NewReader(strings.NewReader(stderr)).ReadAll()
		if err != nil || len(rows) != 2 || len(rows[0]) != 4 || len(rows[1]) != 4 {
			t.Fatalf("invalid error CSV: %s (%v)", stderr, err)
		}
		if rows[0][2] != "TRACE ID" || rows[1][0] != message || rows[1][1] != expected.Code || rows[1][2] != expected.CorrelationID {
			t.Fatalf("lost error fields: %s", stderr)
		}
	default:
		assertRunErrorTable(t, stderr, message, expected)
	}
}

func assertRunErrorTable(t *testing.T, stderr, message string, expected foundry.APIError) {
	t.Helper()
	var rows [][]string
	for line := range strings.SplitSeq(stderr, "\n") {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		rows = append(rows, cells)
	}
	if len(rows) != 2 || !slices.Equal(rows[0], []string{"ERROR", "CODE", "TRACE ID", "HINT"}) || len(rows[1]) != 4 {
		t.Fatalf("invalid error table: %s", stderr)
	}
	if rows[1][0] != message || rows[1][1] != expected.Code || rows[1][2] != expected.CorrelationID {
		t.Fatalf("lost table error fields: %s", stderr)
	}
}

func assertRunErrorJSON(t *testing.T, stderr, message string, expected foundry.APIError) {
	t.Helper()
	var envelope struct {
		Error struct {
			Message, Code, Category, TraceID string
			Retryable                        *bool
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatal(err)
	}
	e := envelope.Error
	if e.Message != message || e.Code != expected.Code || e.Category != expected.Category || e.TraceID != expected.CorrelationID || e.Retryable == nil || *e.Retryable != expected.Retryable {
		t.Fatalf("lost public error fields: %s", stderr)
	}
}
