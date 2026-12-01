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

const defaultLogTableWidth = 120

// LogWriter writes each application record immediately and keeps fixed-size stream state.
type LogWriter struct {
	out, diagnostics io.Writer
	mode             Mode
	timestamps       bool
	template         *template.Template
	csv              *csv.Writer
	header           bool
	widths           []int
	closed           bool
	writeErr         error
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
		return w.tableRecord(item)
	}
}

func (w *LogWriter) tableHeaders() []string {
	if w.timestamps {
		return []string{"TIMESTAMP", "MESSAGE"}
	}
	return []string{"MESSAGE"}
}

func (w *LogWriter) tableRecord(item foundry.LogRecord) error {
	row := []string{item.Message}
	if w.timestamps {
		stamp, err := time.Parse(time.RFC3339Nano, item.Timestamp)
		if err != nil {
			return fault.New(1, "invalid log timestamp")
		}
		row = append([]string{stamp.Round(time.Millisecond).In(w.mode.location()).Format("2006-01-02T15:04:05.000Z07:00")}, row...)
	}
	if w.closed {
		return io.ErrClosedPipe
	}
	var b strings.Builder
	if !w.header {
		w.startTable(&b)
	} else {
		border(&b, w.widths, w.mode, "middle")
	}
	tableRow(&b, row, w.widths, w.mode)
	return w.writeTable(b.String())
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

// Finish closes a successful stream and emits its schema when empty.
func (w *LogWriter) Finish() error {
	if w.csv == nil {
		if w.closed {
			return w.writeErr
		}
		if !w.header && !w.mode.JSON && w.template == nil {
			w.closed = true
			w.writeErr = collectionOutput(w.out, w.tableHeaders(), nil, w.mode)
			return w.writeErr
		}
		return w.Close()
	}
	if err := w.csvHeader(); err != nil {
		return err
	}
	w.csv.Flush()
	return w.csv.Error()
}

func (w *LogWriter) startTable(b *strings.Builder) {
	width := w.mode.Out.Width
	if width <= 0 {
		width = defaultLogTableWidth
	}
	w.widths = []int{max(8, width-4)}
	if w.timestamps {
		w.widths = []int{29, max(8, width-36)}
	}
	w.header = true
	border(b, w.widths, w.mode, "top")
	if !w.mode.NoHeaders {
		tableRow(b, w.tableHeaders(), w.widths, w.mode)
		border(b, w.widths, w.mode, "middle")
	}
}

func (w *LogWriter) writeTable(text string) error {
	if w.writeErr == nil {
		var n int
		n, w.writeErr = io.WriteString(w.out, text)
		if w.writeErr == nil && n != len(text) {
			w.writeErr = io.ErrShortWrite
		}
	}
	return w.writeErr
}

// Close finishes an already started table, including when fetching logs fails.
func (w *LogWriter) Close() error {
	if w.closed {
		return w.writeErr
	}
	w.closed = true
	if len(w.widths) == 0 {
		return w.writeErr
	}
	var b strings.Builder
	border(&b, w.widths, w.mode, "bottom")
	return w.writeTable(b.String())
}
