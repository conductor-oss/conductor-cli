package render

import (
	"io"
	"strings"
	"unicode/utf8"
)

func table(w io.Writer, headers []string, rows [][]string, m Mode) error {
	if m.NoHeaders && len(rows) == 0 {
		return nil
	}
	widths := make([]int, len(headers))
	all := append([][]string{headers}, rows...)
	for _, row := range all {
		for i, v := range row {
			for _, line := range tableLines(v, m.ASCII) {
				widths[i] = max(1, widths[i], utf8.RuneCountInString(line))
			}
		}
	}
	shrink(widths, m.Out.Width)
	var b strings.Builder
	border(&b, widths, m, "top")
	if !m.NoHeaders {
		tableRow(&b, headers, widths, m)
		border(&b, widths, m, "middle")
	}
	for i, row := range rows {
		if i > 0 {
			border(&b, widths, m, "middle")
		}
		tableRow(&b, row, widths, m)
	}
	border(&b, widths, m, "bottom")
	_, err := io.WriteString(w, b.String())
	return err
}
func shrink(widths []int, terminal int) {
	if terminal <= 0 {
		return
	}
	for {
		total := 3*len(widths) + 1
		largest := 0
		for i, v := range widths {
			total += v
			if v > widths[largest] {
				largest = i
			}
		}
		if total <= terminal || widths[largest] <= 8 {
			return
		}
		widths[largest]--
	}
}
func border(b *strings.Builder, widths []int, m Mode, kind string) {
	chars := []string{"+", "+", "+", "-"}
	if !m.ASCII {
		chars = map[string][]string{"top": {"┌", "┬", "┐", "─"}, "middle": {"├", "┼", "┤", "─"}, "bottom": {"└", "┴", "┘", "─"}}[kind]
	}
	b.WriteString(chars[0])
	for i, width := range widths {
		b.WriteString(strings.Repeat(chars[3], width+2))
		if i < len(widths)-1 {
			b.WriteString(chars[1])
		}
	}
	b.WriteString(chars[2] + "\n")
}
func tableLines(value string, ascii bool) []string {
	return strings.Split(strings.ReplaceAll(safeText(value, ascii, true), "\t", "    "), "\n")
}

func tableRow(b *strings.Builder, row []string, widths []int, m Mode) {
	cells := make([][]string, len(row))
	height := 1
	for i, v := range row {
		for _, line := range tableLines(v, m.ASCII) {
			runes := []rune(line)
			if len(runes) == 0 {
				cells[i] = append(cells[i], "")
			}
			for start := 0; start < len(runes); start += widths[i] {
				cells[i] = append(cells[i], string(runes[start:min(start+widths[i], len(runes))]))
			}
		}
		height = max(height, len(cells[i]))
	}
	sep := "|"
	if !m.ASCII {
		sep = "│"
	}
	for line := range height {
		b.WriteString(sep)
		for i, cell := range cells {
			text := ""
			if line < len(cell) {
				text = cell[line]
			}
			b.WriteString(" " + state(text, m.Out.Color) + strings.Repeat(" ", widths[i]-utf8.RuneCountInString(text)) + " " + sep)
		}
		b.WriteByte('\n')
	}
}
