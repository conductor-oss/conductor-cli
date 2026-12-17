package render

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
)

func Safe(value string, ascii bool) string {
	return safeText(value, ascii, false)
}

func safeText(value string, ascii, multiline bool) string {
	var b strings.Builder
	for _, r := range strings.ReplaceAll(value, "\r\n", "\n") {
		switch {
		case r == '\n' || r == '\t':
			if multiline {
				b.WriteRune(r)
			} else {
				b.WriteByte(' ')
			}
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || pictographic(r) || (ascii && r > 127):
			b.WriteByte('?')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
func pictographic(r rune) bool {
	return r >= 0x1f000 && r <= 0x1faff || r >= 0x2600 && r <= 0x27ff || r >= 0x2190 && r <= 0x23ff || slices.Contains([]rune{0xa9, 0xae, 0x203c, 0x2049, 0x2122, 0x2139, 0x24c2, 0x3030, 0x303d, 0x3297, 0x3299, 0x20e3}, r) || r >= 0xfe00 && r <= 0xfe0f || r >= 0x2b00 && r <= 0x2bff
}
func JSON(w io.Writer, value any) error {
	data, err := json.MarshalIndent(secondPrecision(value), "", "  ")
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, r := range string(data) {
		if r <= 127 {
			b.WriteRune(r)
			continue
		}
		for _, unit := range utf16.Encode([]rune{r}) {
			fmt.Fprintf(&b, `\u%04x`, unit)
		}
	}
	b.WriteByte('\n')
	_, err = io.WriteString(w, b.String())
	return err
}
func Error(w io.Writer, err error, m Mode) error {
	f := fault.From(err)
	m = m.stderr()
	// Result templates describe successful values; errors keep their own schema.
	m.Format = ""
	m.NoHeaders = false
	return Result(w, errorResult{Error: f}, m)
}

// Errors renders batch failures with one header and preserves each JSON error envelope.
func Errors(w io.Writer, failures []error, m Mode) error {
	if len(failures) == 0 {
		return nil
	}
	items := make([]errorResult, len(failures))
	for i, err := range failures {
		items[i] = errorResult{Error: fault.From(err)}
	}
	m = m.stderr()
	m.Format, m.NoHeaders = "", false
	return Result(w, items, m)
}

// Warning reports a diagnostic even when machine-readable output is selected.
func Warning(w io.Writer, message string, m Mode) error {
	m = m.stderr()
	m.Format, m.NoHeaders = "", false
	return Result(w, warningResult{Warning: message}, m)
}

type warningResult struct {
	Warning string `json:"warning"`
}

type errorResult struct {
	Error *fault.Error `json:"error"`
}

func Result(w io.Writer, value any, m Mode) error {
	if m.JSON {
		return JSON(w, value)
	}
	if m.Format != "" {
		return templateOutput(w, value, m)
	}
	if m.Plain && !m.CSV {
		return plainOutput(w, value, m)
	}
	headers, rows, err := resultRows(value, m)
	if err != nil {
		return err
	}
	return collectionOutput(w, headers, rows, m)
}
func state(value string, color bool) string {
	if !color {
		return value
	}
	style := map[string]string{"SUCCEEDED": "32", "FAILED": "31", "CANCELLED": "31", "RUNNING": "33", "BUILDING": "33"}[value]
	if style == "" {
		return value
	}
	return "\x1b[" + style + "m" + value + "\x1b[0m"
}

func collectionOutput(w io.Writer, headers []string, rows [][]string, m Mode) error {
	if m.CSV {
		return csvOutput(w, headers, rows, m)
	}
	return table(w, headers, rows, m)
}

func csvOutput(w io.Writer, headers []string, rows [][]string, m Mode) error {
	cw := csv.NewWriter(w)
	cw.UseCRLF = true
	if !m.NoHeaders {
		if err := cw.Write(headers); err != nil {
			return err
		}
	}
	for _, row := range rows {
		cells := make([]string, len(row))
		for i, v := range row {
			cells[i] = Safe(v, m.ASCII)
		}
		if err := cw.Write(cells); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// Notice renders a human-only message with stderr styling.
func Notice(w io.Writer, label, message string, m Mode) error {
	if m.JSON || m.CSV || m.Format != "" {
		return nil
	}
	return collectionOutput(w, []string{label}, [][]string{{message}}, m.stderr())
}
