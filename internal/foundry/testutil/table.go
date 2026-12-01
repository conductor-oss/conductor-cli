package testutil

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// TableCells extracts single-line cells for semantic fixtures. Wrapped or
// multiline rows are rejected; assert those values before rendering instead.
func TableCells(t testing.TB, output string) [][]string {
	t.Helper()
	rows, err := tableCells(output, false)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// TableText returns physical display lines as TSV for text assertions.
// It does not reconstruct logical values from wrapped or multiline cells.
func TableText(t testing.TB, output string) string {
	t.Helper()
	cells, err := tableCells(output, true)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, row := range cells {
		b.WriteString(strings.Join(row, "\t"))
		b.WriteByte('\n')
	}
	return b.String()
}

func tableCells(output string, physical bool) ([][]string, error) {
	if output == "" {
		return nil, nil
	}
	lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")
	if len(lines) < 2 || !strings.HasSuffix(output, "\n") {
		return nil, fmt.Errorf("expected complete bordered table: %q", output)
	}
	frame, err := parseTableFrame(lines[0], lines[len(lines)-1])
	if err != nil {
		return nil, err
	}
	var rows [][]string
	rowLines := 0
	for _, line := range lines[1 : len(lines)-1] {
		if line == frame.separator {
			rowLines = 0
			continue
		}
		rowLines++
		if !physical && rowLines > 1 {
			return nil, errors.New("wrapped or multiline fixture row: assert schema values before rendering")
		}
		cells, err := frame.cells(line)
		if err != nil {
			return nil, err
		}
		rows = append(rows, cells)
	}
	return rows, nil
}

type tableFrame struct {
	boundaries []int
	side       rune
	separator  string
}

func parseTableFrame(first, last string) (tableFrame, error) {
	top, middle, bottom, side, horizontal := "┌┬┐", "├┼┤", "└┴┘", '│', '─'
	if strings.HasPrefix(first, "+") {
		top, middle, bottom, side, horizontal = "+++", "+++", "+++", '|', '-'
	}
	frame := tableFrame{side: side}
	for i, r := range []rune(first) {
		if strings.ContainsRune(top, r) {
			frame.boundaries = append(frame.boundaries, i)
		} else if r != horizontal {
			return frame, fmt.Errorf("invalid table border: %q", first)
		}
	}
	if len(frame.boundaries) < 2 || frame.boundaries[0] != 0 {
		return frame, fmt.Errorf("invalid table border: %q", first)
	}
	if first != frame.border(top, horizontal) || last != frame.border(bottom, horizontal) {
		return frame, fmt.Errorf("invalid table framing: %q ... %q", first, last)
	}
	frame.separator = frame.border(middle, horizontal)
	return frame, nil
}

func (f tableFrame) border(chars string, horizontal rune) string {
	var b strings.Builder
	runes := []rune(chars)
	b.WriteRune(runes[0])
	for i := 1; i < len(f.boundaries); i++ {
		b.WriteString(strings.Repeat(string(horizontal), f.boundaries[i]-f.boundaries[i-1]-1))
		if i == len(f.boundaries)-1 {
			b.WriteRune(runes[2])
		} else {
			b.WriteRune(runes[1])
		}
	}
	return b.String()
}

func (f tableFrame) cells(line string) ([]string, error) {
	runes := []rune(line)
	if len(runes) != f.boundaries[len(f.boundaries)-1]+1 {
		return nil, fmt.Errorf("table row width differs from border: %q", line)
	}
	var cells []string
	for i, position := range f.boundaries {
		if runes[position] != f.side {
			return nil, fmt.Errorf("invalid table column boundary: %q", line)
		}
		if i > 0 {
			cells = append(cells, strings.TrimSpace(string(runes[f.boundaries[i-1]+1:position])))
		}
	}
	return cells, nil
}
