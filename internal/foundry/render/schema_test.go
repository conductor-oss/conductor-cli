package render

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func stageReceipt() core.Created {
	return core.Created{Accepted: core.Accepted{Identifier: "demo", ID: "deployment", RunID: "run", State: "SUCCEEDED", Run: &foundry.Run{RunID: "run", Action: "CREATE_DEPLOYMENT", State: "SUCCEEDED", Stages: []foundry.Stage{{StageID: "s1", Action: "BUILD", State: "SUCCEEDED"}, {StageID: "s2", Action: "DEPLOY", State: "SUCCEEDED"}}}}, Image: core.Image{ArtifactID: "artifact", ImageRef: "image", Digest: "digest"}}
}

func TestStageRowsPreserveParent(t *testing.T) {
	receipt := stageReceipt()
	headers, rows, err := resultRows(receipt, Mode{})
	if err != nil || len(rows) != 2 {
		t.Fatalf("want two stages: %v (%v)", rows, err)
	}
	parent := []string{"demo", "deployment", "run", "SUCCEEDED", "artifact", "image", "digest", "CREATE_DEPLOYMENT", "-"}
	stages := [][]string{{"s1", "BUILD", "SUCCEEDED"}, {"s2", "DEPLOY", "SUCCEEDED"}}
	for i, row := range rows {
		if len(row) < 12 || !slices.Equal(row[:9], parent) || !slices.Equal(row[9:12], stages[i]) {
			t.Fatalf("incorrect stage row: %v", row)
		}
	}
	receipt.Run.Stages = nil
	emptyHeaders, rows, err := resultRows(receipt, Mode{})
	if err != nil || len(rows) != 1 || !slices.Equal(headers, emptyHeaders) {
		t.Fatalf("empty child lost parent or changed columns: %v %v (%v)", emptyHeaders, rows, err)
	}
}

func TestBatchRowsAndEmptySchema(t *testing.T) {
	headers, rows, err := resultRows([]any{stageReceipt(), stageReceipt()}, Mode{})
	if err != nil || len(headers) == 0 || headers[0] != "IDENTIFIER" || len(rows) != 4 {
		t.Fatalf("batch rows: %v %v (%v)", headers, rows, err)
	}
	headers, rows, err = resultRows([]core.Sandbox{}, Mode{})
	want := []string{"IDENTIFIER", "ID", "DEPLOYMENT STATUS", "RESOURCE", "RESOURCE TYPE", "RESOURCE STATUS", "RESOURCE LIST", "RUN STATUS", "RUN ACTION", "RUN ID", "WORKSPACE", "KIND", "CREATED"}
	if err != nil || len(rows) != 0 || !slices.Equal(headers, want) {
		t.Fatalf("empty schema: %v %v (%v)", headers, rows, err)
	}
}

func TestTemplates(t *testing.T) {
	for _, tc := range []struct{ format, want string }{
		{"{{.identifier}}:{{.run.state}}", "demo:SUCCEEDED\n"},
		{"{{range .run.stages}}{{.action}} {{end}}", "BUILD DEPLOY \n"},
		{"table {{.identifier}}\t{{.run.state}}", "IDENTIFIER\tRUN.STATE\ndemo\tSUCCEEDED\n"},
	} {
		var out bytes.Buffer
		if err := Result(&out, stageReceipt(), Mode{Options: Options{Format: tc.format}}); err != nil {
			t.Fatal(err)
		}
		got := out.String()
		if strings.HasPrefix(tc.format, "table ") {
			got = testutil.TableText(t, got)
		}
		if got != tc.want {
			t.Fatalf("%q: %q", tc.format, out.String())
		}
	}
	for _, format := range []string{"{{", "table {{range .run.stages}}{{.action}}{{end}}"} {
		if ValidateFormat(format) == nil {
			t.Fatalf("invalid format accepted: %s", format)
		}
	}
	var out bytes.Buffer
	if err := Result(&out, stageReceipt(), Mode{Options: Options{Format: "{{.missing}}"}}); err == nil || out.Len() != 0 {
		t.Fatalf("missing field: %v %s", err, out.String())
	}
}

func TestStageJSONAndCSV(t *testing.T) {
	var out bytes.Buffer
	out.Reset()
	if err := Result(&out, stageReceipt(), Mode{Options: Options{JSON: true}}); err != nil {
		t.Fatal(err)
	}
	var decoded core.Created
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil || len(decoded.Run.Stages) != 2 {
		t.Fatalf("JSON flattened: %s", out.String())
	}
	out.Reset()
	if err := Result(&out, stageReceipt(), Mode{Options: Options{CSV: true}}); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&out).ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("CSV rows: %v (%v)", rows, err)
	}
}
