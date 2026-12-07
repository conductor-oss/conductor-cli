package testutil

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Minimal screen model for progress erasure and cursor movement. Assertions use
// the visible screen as well as raw output, so stripping ANSI cannot hide stale text.
type terminalScreen struct {
	lines    [][]rune
	row, col int
}

var terminalTokens = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]|(?s:.)")

// Screen renders the terminal controls used by CLI progress and prompts.
func Screen(text string) string {
	s := terminalScreen{lines: [][]rune{{}}}
	for _, token := range terminalTokens.FindAllString(text, -1) {
		if strings.HasPrefix(token, "\x1b[") {
			s.control(token)
		} else {
			s.character([]rune(token)[0])
		}
	}
	lines := make([]string, len(s.lines))
	for i, line := range s.lines {
		lines[i] = string(line)
	}
	return strings.Join(lines, "\n")
}

func (s *terminalScreen) ensureRow() {
	for len(s.lines) <= s.row {
		s.lines = append(s.lines, nil)
	}
}

func (s *terminalScreen) control(token string) {
	kind := token[len(token)-1]
	param, _, _ := strings.Cut(token[2:len(token)-1], ";")
	n, err := strconv.Atoi(param)
	if err != nil {
		n = 1
		if kind == 'K' || kind == 'J' {
			n = 0
		}
	}
	switch kind {
	case 'A':
		s.row = max(0, s.row-n)
	case 'B':
		s.row += n
	case 'C':
		s.col += n
	case 'D':
		s.col = max(0, s.col-n)
	case 'G':
		s.col = max(0, n-1)
	case 'K':
		s.erase(n)
	case 'J':
		s.eraseDisplay(n)
	case 'L':
		s.ensureRow()
		s.lines = append(s.lines[:s.row], append(make([][]rune, n), s.lines[s.row:]...)...)
	}
	s.ensureRow()
}

func (s *terminalScreen) eraseDisplay(mode int) {
	s.erase(mode)
	if mode == 0 || mode == 2 {
		s.lines = s.lines[:s.row+1]
	}
	if mode == 1 || mode == 2 {
		for i := range s.row {
			s.lines[i] = nil
		}
	}
}

func (s *terminalScreen) erase(mode int) {
	s.ensureRow()
	switch mode {
	case 2:
		s.lines[s.row] = nil
	case 1:
		for i := range min(s.col+1, len(s.lines[s.row])) {
			s.lines[s.row][i] = ' '
		}
	default:
		s.lines[s.row] = s.lines[s.row][:min(s.col, len(s.lines[s.row]))]
	}
}

func (s *terminalScreen) character(r rune) {
	switch r {
	case '\r':
		s.col = 0
	case '\n':
		s.row++
	case '\b':
		s.col = max(0, s.col-1)
	default:
		if !unicode.IsPrint(r) {
			return
		}
		s.ensureRow()
		for len(s.lines[s.row]) <= s.col {
			s.lines[s.row] = append(s.lines[s.row], ' ')
		}
		s.lines[s.row][s.col] = r
		s.col++
	}
	s.ensureRow()
}
