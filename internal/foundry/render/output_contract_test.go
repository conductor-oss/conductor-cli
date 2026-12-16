package render

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestDefaultOutputAlwaysUsesTables(t *testing.T) {
	failure := fault.New(8, "run run-123: FAILED: Job failed")
	failure.Code, failure.TraceID = "JOB_FAILED", "run-123"
	for _, tty := range []bool{false, true} {
		for _, ascii := range []bool{false, true} {
			for _, noHeaders := range []bool{false, true} {
				mode := Resolve(Options{ASCII: &ascii, NoHeaders: noHeaders, Color: "never"}, nil, Stream{Terminal: tty, Width: 80}, Stream{Terminal: !tty, Width: 80})
				for name, write := range map[string]func(io.Writer) error{
					"result": func(w io.Writer) error { return Result(w, map[string]string{"name": "demo"}, mode) },
					"error":  func(w io.Writer) error { return Error(w, failure, mode) },
				} {
					var out bytes.Buffer
					if err := write(&out); err != nil {
						t.Fatal(err)
					}
					first, last, side := "┌", "┘\n", "│"
					if ascii {
						first, last, side = "+", "+\n", "|"
					}
					if !strings.HasPrefix(out.String(), first) || !strings.HasSuffix(out.String(), last) || !strings.Contains(out.String(), side) {
						t.Fatalf("%s tty=%t ascii=%t noHeaders=%t: %q", name, tty, ascii, noHeaders, out.String())
					}
					if strings.Contains(out.String(), "\t") || strings.Contains(out.String(), "  code:") {
						t.Fatalf("non-table fallback: %q", out.String())
					}
				}
			}
		}
	}
}

func TestErrorOutputFormats(t *testing.T) {
	failure := fault.New(8, "run run-123: FAILED: Job failed")
	failure.Code, failure.TraceID, failure.Hint = "JOB_FAILED", "run-123", "Inspect the run"
	var out bytes.Buffer
	if err := Error(&out, failure, Mode{Options: Options{CSV: true}}); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&out).ReadAll()
	if err != nil || len(rows) != 2 || strings.Join(rows[0], ",") != "ERROR,CODE,TRACE ID,HINT" || rows[1][0] != failure.Message || rows[1][1] != failure.Code || rows[1][2] != failure.TraceID || rows[1][3] != failure.Hint {
		t.Fatalf("CSV error: %v, %v", rows, err)
	}
	out.Reset()
	if err := Error(&out, failure, Mode{Options: Options{JSON: true}}); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Error fault.Error `json:"error"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.Error.Code != failure.Code || result.Error.TraceID != failure.TraceID {
		t.Fatalf("JSON error: %s, %v", out.String(), err)
	}
}

func TestPlainErrorOutput(t *testing.T) {
	failure := fault.New(5, "login failed for https://foundry.example.com/deployments")
	failure.Code, failure.TraceID, failure.Hint = "UNAUTHORIZED", "trace-123", "Run conductor deployments login --help."
	var out bytes.Buffer
	mode := Mode{Plain: true, Err: Display{Width: 20}}
	if err := Error(&out, failure, mode); err != nil {
		t.Fatal(err)
	}
	want := "Error: " + failure.Message + "\n" + failure.Hint + "\n"
	if out.String() != want {
		t.Fatalf("plain error=%q, want=%q", out.String(), want)
	}
}

func TestErrorIgnoresResultTemplate(t *testing.T) {
	failure := fault.New(8, "Job failed")
	failure.Code = "JOB_FAILED"
	var out bytes.Buffer
	for _, format := range []string{"{{.identifier}}", "{{"} {
		out.Reset()
		if err := Error(&out, failure, Mode{Options: Options{Format: format}}); err != nil || !strings.HasPrefix(out.String(), "┌") || !strings.Contains(out.String(), "JOB_FAILED") {
			t.Fatalf("result template hid error: %q, %v", out.String(), err)
		}
	}
}

func TestDefaultOutputRequiresSchema(t *testing.T) {
	var out bytes.Buffer
	value := struct{ Undeclared string }{Undeclared: "value"}
	if err := Result(&out, value, Mode{}); err == nil || out.Len() != 0 {
		t.Fatalf("undeclared result used a fallback: %q (%v)", out.String(), err)
	}
}

func TestErrorsKeepHeadersAndCSVStaysUncolored(t *testing.T) {
	mode := Resolve(Options{CSV: true, NoHeaders: true, Color: "always"}, nil, Stream{Terminal: false, Width: 0}, Stream{Terminal: true, Width: 0})
	if !mode.Err.Color || mode.Out.Color {
		t.Fatal("CSV disabled diagnostic colors or enabled result colors")
	}
	var out bytes.Buffer
	if err := Error(&out, fault.New(2, "failed"), mode); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "ERROR,CODE,") || strings.Contains(out.String(), "\x1b") {
		t.Fatal(out.String())
	}
	out.Reset()
	mode.CSV = false
	if err := Error(&out, fault.New(2, "failed"), mode); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "ERROR") {
		t.Fatal("unlabeled error", out.String())
	}
}

func TestRenderersSelectDestinationWidth(t *testing.T) {
	for _, widths := range [][2]int{{0, 48}, {48, 0}} {
		mode := Resolve(Options{Color: "never"}, nil, Stream{Width: widths[0]}, Stream{Width: widths[1]})
		message := strings.Repeat("x", 90)
		for name, tc := range map[string]struct {
			width int
			write func(io.Writer) error
		}{
			"result":  {widths[0], func(w io.Writer) error { return Result(w, map[string]string{"value": message}, mode) }},
			"error":   {widths[1], func(w io.Writer) error { return Error(w, fault.New(1, message), mode) }},
			"batch":   {widths[1], func(w io.Writer) error { return Errors(w, []error{fault.New(1, message), fault.New(1, message)}, mode) }},
			"notice":  {widths[1], func(w io.Writer) error { return Notice(w, "NEXT", message, mode) }},
			"warning": {widths[1], func(w io.Writer) error { return Warning(w, message, mode) }},
		} {
			var out bytes.Buffer
			if err := tc.write(&out); err != nil {
				t.Fatal(err)
			}
			line, _, _ := strings.Cut(out.String(), "\n")
			width := len([]rune(line))
			if tc.width > 0 && width > tc.width || tc.width == 0 && width < 90 {
				t.Fatalf("%s used wrong stream width: %d", name, width)
			}
		}
	}
}

func TestNoticeSuppression(t *testing.T) {
	for _, options := range []Options{{JSON: true}, {CSV: true}, {Format: "{{.name}}"}} {
		var out bytes.Buffer
		if err := Notice(&out, "NEXT", "next step", Mode{Options: options}); err != nil || out.Len() != 0 {
			t.Fatalf("notice in explicit format: %q %v", out.String(), err)
		}
	}
}

func TestRendererStreamColors(t *testing.T) {
	for _, tty := range []bool{false, true} {
		mode := Resolve(Options{}, map[string]string{"TERM": "xterm"}, Stream{Terminal: tty}, Stream{Terminal: !tty})
		var out, stderr bytes.Buffer
		if err := Result(&out, map[string]string{"state": "FAILED"}, mode); err != nil {
			t.Fatal(err)
		}
		if err := Notice(&stderr, "STATE", "FAILED", mode); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), "\x1b") != tty || strings.Contains(stderr.String(), "\x1b") == tty {
			t.Fatal("wrong stream color")
		}
	}
}

func TestErrorMetadataIsSingleLineASCII(t *testing.T) {
	failure := fault.New(8, "failure")
	failure.Code, failure.TraceID = "BAD\ncodé", "trace\r\nidé"
	var out bytes.Buffer
	if err := Error(&out, failure, Mode{}); err != nil {
		t.Fatal(err)
	}
	rows := testutil.TableCells(t, out.String())
	if rows[1][1] != "BAD cod?" || rows[1][2] != "trace id?" {
		t.Fatal(rows)
	}
	out.Reset()
	if err := Error(&out, failure, Mode{Options: Options{JSON: true}}); err != nil {
		t.Fatal(err)
	}
	var decoded errorResult
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Error.Code != failure.Code || decoded.Error.TraceID != failure.TraceID {
		t.Fatal("JSON metadata changed")
	}
}
