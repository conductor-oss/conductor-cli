package render

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func logSample() foundry.LogRecord {
	return foundry.LogRecord{Type: "log", Timestamp: "2026-10-28T20:00:00.123Z", ObservedAt: "2026-10-28T20:00:00.123456789Z", Message: "first\nsecond", Source: foundry.LogSource{ID: "opaque"}}
}

func TestLogRendering(t *testing.T) {
	for _, format := range []string{"text", "json", "csv", "template"} {
		t.Run(format, func(t *testing.T) {
			var out, diagnostics bytes.Buffer
			mode := Mode{Options: Options{Timezone: "utc"}, Location: time.UTC}
			mode = logTestMode(format, mode)
			w, err := NewLogWriter(&out, &diagnostics, mode, true)
			if err != nil {
				t.Fatal(err)
			}
			sample := logSample()
			if err = w.Record(sample); err != nil {
				t.Fatal(err)
			}
			first := out.String()
			if first == "" {
				t.Fatal("record was buffered")
			}
			if format != "text" {
				assertLogRendering(t, format, first, sample)
			}
			if err = w.Record(sample); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(out.String(), first) {
				t.Fatal("output changed")
			}
			if err = w.Finish(); err != nil {
				t.Fatal(err)
			}
			assertFinishedLogs(t, format, out.String())
		})
	}
}

func TestLogsMissingObservedAtAndTextSafety(t *testing.T) {
	sample := logSample()
	sample.ObservedAt = ""
	sample.Message = "text\x1b[2J\runsafe"
	var out bytes.Buffer
	w, _ := NewLogWriter(&out, &out, Mode{Options: Options{JSON: true}}, false)
	if err := w.Record(sample); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "observedAt") {
		t.Fatal("fabricated observation")
	}
	out.Reset()
	w, _ = NewLogWriter(&out, &out, Mode{}, false)
	if err := w.Record(sample); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(out.String(), "\x1b\r") {
		t.Fatal("terminal control leaked")
	}
}

func TestLogTimezone(t *testing.T) {
	var out bytes.Buffer
	mode := Mode{Location: time.FixedZone("test", -7*3600)}
	w, _ := NewLogWriter(&out, &out, mode, true)
	if err := w.Record(logSample()); err != nil {
		t.Fatal(err)
	}
	if err := w.Finish(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(testutil.TableText(t, out.String()), "2026-10-28T13:00:00.123-07:00\tfirst") {
		t.Fatal(out.String())
	}
}

func TestLogTableRejected(t *testing.T) {
	var out bytes.Buffer
	if _, err := NewLogWriter(&out, &out, Mode{Options: Options{Format: "table {{.message}}"}}, false); err == nil {
		t.Fatal("table accepted")
	}
}

func assertLogRendering(t *testing.T, format, first string, sample foundry.LogRecord) {
	t.Helper()
	switch format {
	case "text":
		if testutil.TableText(t, first) != "TIMESTAMP\tMESSAGE\n2026-10-28T20:00:00.123Z\tfirst\n\tsecond\n" {
			t.Fatal(first)
		}
	case "json":
		var decoded foundry.LogRecord
		if json.Unmarshal([]byte(first), &decoded) != nil || decoded != sample {
			t.Fatal(first)
		}
	case "csv":
		assertLogCSV(t, first, sample)
	case "template":
		if first != sample.Timestamp+" "+sample.ObservedAt+" opaque\n" {
			t.Fatal(first)
		}
	}
}

func TestLogTimestampRounding(t *testing.T) {
	for _, tc := range []struct {
		stamp string
		want  string
	}{
		{"2026-10-28T20:00:00Z", "2026-10-28T20:00:00.000Z"},
		{"2026-10-28T20:00:00.000499999Z", "2026-10-28T20:00:00.000Z"},
		{"2026-10-28T20:00:00.0005Z", "2026-10-28T20:00:00.001Z"},
		{"2026-10-28T20:00:00.123499999Z", "2026-10-28T20:00:00.123Z"},
		{"2026-10-28T20:00:00.1235Z", "2026-10-28T20:00:00.124Z"},
		{"2026-10-28T23:59:59.9995Z", "2026-10-29T00:00:00.000Z"},
	} {
		t.Run(tc.stamp, func(t *testing.T) {
			var out bytes.Buffer
			w, err := NewLogWriter(&out, io.Discard, Mode{Location: time.UTC}, true)
			if err != nil {
				t.Fatal(err)
			}
			sample := logSample()
			sample.Timestamp = tc.stamp
			if err := w.Record(sample); err != nil {
				t.Fatal(err)
			}
			if err := w.Finish(); err != nil {
				t.Fatal(err)
			}
			want := "TIMESTAMP\tMESSAGE\n" + tc.want + "\tfirst\n\tsecond\n"
			if testutil.TableText(t, out.String()) != want {
				t.Fatalf("got %q, want %q", out.String(), want)
			}
		})
	}
}

func logTestMode(format string, mode Mode) Mode {
	switch format {
	case "json":
		mode.JSON = true
	case "csv":
		mode.CSV = true
	case "template":
		mode.Format = "{{.timestamp}} {{.observedAt}} {{.source.id}}"
	}
	return mode
}

func assertLogCSV(t *testing.T, first string, sample foundry.LogRecord) {
	t.Helper()
	rows, e := csv.NewReader(strings.NewReader(first)).ReadAll()
	if e != nil || len(rows) != 2 || rows[1][0] != sample.Timestamp || rows[1][1] != sample.ObservedAt || rows[1][2] != sample.Source.ID || rows[1][3] != sample.Message {
		t.Fatalf("%v: %s", e, first)
	}
}

type failedLogWriter struct{ err error }

func (w failedLogWriter) Write([]byte) (int, error) { return 0, w.err }

func TestLogRenderPreservesWriterErrors(t *testing.T) {
	expected := errors.New("downstream failed")
	for _, options := range []Options{{}, {JSON: true}, {CSV: true}, {Format: "{{.message}}"}} {
		writer, err := NewLogWriter(failedLogWriter{expected}, io.Discard, Mode{Options: options}, false)
		if err != nil {
			t.Fatal(err)
		}
		if err = writer.Record(logSample()); !errors.Is(err, expected) {
			t.Fatalf("writer error identity lost: %v", err)
		}
	}
}

func TestLogEmptyCSVHeader(t *testing.T) {
	var out bytes.Buffer
	writer, err := NewLogWriter(&out, io.Discard, Mode{Options: Options{CSV: true}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = writer.Finish(); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&out).ReadAll()
	if err != nil || len(rows) != 1 || rows[0][0] != "TIMESTAMP" {
		t.Fatalf("empty CSV schema: %v %v", rows, err)
	}
}

func TestLogTableStreamsWithStableColumns(t *testing.T) {
	for _, ascii := range []bool{false, true} {
		for _, timestamps := range []bool{false, true} {
			var out bytes.Buffer
			w, err := NewLogWriter(&out, io.Discard, Mode{ASCII: ascii, Out: Display{Width: 60}, Location: time.UTC}, timestamps)
			if err != nil {
				t.Fatal(err)
			}
			for _, message := range []string{"short", strings.Repeat("long", 25), "last | message"} {
				sample := logSample()
				sample.Message = message
				before := out.Len()
				if err := w.Record(sample); err != nil {
					t.Fatal(err)
				}
				if out.Len() == before {
					t.Fatal("record buffered")
				}
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			finished := out.String()
			if err := w.Finish(); err != nil || out.String() != finished {
				t.Fatal("finish repeated output", err)
			}
			if strings.Count(finished, "MESSAGE") != 1 {
				t.Fatal("repeated header", finished)
			}
			assertLogWidth(t, finished, 60)
			if !strings.Contains(testutil.TableText(t, finished), "last | message") {
				t.Fatal(finished)
			}
		}
	}
}

func TestEmptyLogsWithoutHeaders(t *testing.T) {
	var out bytes.Buffer
	w, err := NewLogWriter(&out, io.Discard, Mode{Options: Options{NoHeaders: true}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Finish(); err != nil || out.Len() != 0 {
		t.Fatalf("empty logs: %q, %v", out.String(), err)
	}
}

func assertFinishedLogs(t *testing.T, format, output string) {
	t.Helper()
	if format == "text" {
		want := "TIMESTAMP\tMESSAGE\n" + strings.Repeat("2026-10-28T20:00:00.123Z\tfirst\n\tsecond\n", 2)
		if testutil.TableText(t, output) != want {
			t.Fatal(output)
		}
	}
	if (format == "csv" || format == "text") && strings.Count(output, "TIMESTAMP") != 1 {
		t.Fatal("repeated header")
	}
}

func assertLogWidth(t *testing.T, finished string, width int) {
	t.Helper()
	for line := range strings.SplitSeq(strings.TrimSuffix(finished, "\n"), "\n") {
		if len([]rune(line)) != width {
			t.Fatalf("unstable width: %q", line)
		}
	}
}

func TestEmptyLogTableCannotResumeAfterFinish(t *testing.T) {
	w, err := NewLogWriter(io.Discard, io.Discard, Mode{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Finish(); err != nil {
		t.Fatal(err)
	}
	if err := w.Record(logSample()); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("record after finish: %v", err)
	}
}
