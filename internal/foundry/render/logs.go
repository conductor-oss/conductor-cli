package render

import (
	"encoding/csv"
	"encoding/json"
	"io"
	"strings"
	"text/template"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

// LogWriter writes each application record immediately and keeps fixed-size stream state.
type LogWriter struct {
	out, diagnostics io.Writer
	mode             Mode
	timestamps       bool
	template         *template.Template
	csv              *csv.Writer
	header           bool
}

func NewLogWriter(out, diagnostics io.Writer, mode Mode, timestamps bool) (*LogWriter, error) {
	w := &LogWriter{out: out, diagnostics: diagnostics, mode: mode, timestamps: timestamps}
	if mode.Format != "" {
		t, table, err := parseFormat(mode.Format)
		if err != nil {
			return nil, err
		}
		if table {
			return nil, fault.New(2, "logs does not support table templates; use a per-record --format")
		}
		w.template = t
	}
	if mode.CSV {
		w.csv = csv.NewWriter(out)
		w.csv.UseCRLF = true
	}
	return w, nil
}

func (w *LogWriter) Record(item foundry.LogRecord) error {
	switch {
	case w.mode.JSON:
		return json.NewEncoder(w.out).Encode(item)
	case w.csv != nil:
		return w.csvRecord(item)
	case w.template != nil:
		return w.templateRecord(item)
	default:
		return w.textRecord(item)
	}
}

func (w *LogWriter) textRecord(item foundry.LogRecord) error {
	line := safeText(item.Message, w.mode.ASCII, true)
	if !strings.HasSuffix(line, "\n") {
		line += "\n"
	}
	if w.timestamps {
		stamp, err := time.Parse(time.RFC3339Nano, item.Timestamp)
		if err != nil {
			return fault.New(1, "invalid log timestamp")
		}
		line = stamp.Round(time.Millisecond).In(w.mode.location()).Format("2006-01-02T15:04:05.000Z07:00") + " " + line
	}
	_, err := io.WriteString(w.out, line)
	return err
}

func (w *LogWriter) csvRecord(item foundry.LogRecord) error {
	if err := w.csvHeader(); err != nil {
		return err
	}
	if err := w.csv.Write([]string{item.Timestamp, item.ObservedAt, item.Source.ID, item.Message}); err != nil {
		return err
	}
	w.csv.Flush()
	return w.csv.Error()
}

func (w *LogWriter) templateRecord(item foundry.LogRecord) error {
	// Convert only this record; the general renderer rounds timestamps to seconds.
	data, err := json.Marshal(item)
	if err != nil {
		return err
	}
	var object map[string]any
	if err = json.Unmarshal(data, &object); err != nil {
		return err
	}

	output := logTemplateWriter{out: w.out}
	if err = w.template.Execute(&output, safeTemplateValue(object, w.mode.ASCII)); err != nil {
		if output.err != nil {
			return output.err
		}
		return fault.New(2, "cannot render --format: "+err.Error())
	}
	if output.last != '\n' {
		_, err = io.WriteString(w.out, "\n")
	}
	return err
}

// Templates write directly to preserve bounded memory and writer error identity.
type logTemplateWriter struct {
	out  io.Writer
	last byte
	err  error
}

func (w *logTemplateWriter) Write(p []byte) (int, error) {
	n, err := w.out.Write(p)
	if n > 0 {
		w.last = p[n-1]
	}
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	w.err = err
	return n, err
}

func (w *LogWriter) csvHeader() error {
	if w.header {
		return nil
	}
	w.header = true
	if w.mode.NoHeaders {
		return nil
	}
	return w.csv.Write([]string{"TIMESTAMP", "OBSERVED AT", "SOURCE ID", "MESSAGE"})
}

// Finish flushes a successful stream and emits the CSV header when empty.
func (w *LogWriter) Finish() error {
	if w.csv == nil {
		return nil
	}
	if err := w.csvHeader(); err != nil {
		return err
	}
	w.csv.Flush()
	return w.csv.Error()
}
