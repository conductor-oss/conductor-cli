package progress

import (
	"io"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Display delegates terminal rendering and cursor cleanup to Bubble Tea.
// Callers serialize updates and close the display before writing directly.
type Display struct {
	program *tea.Program
	done    chan struct{}
}

func NewDisplay(out io.Writer, width int) *Display {
	d := &Display{done: make(chan struct{})}
	d.program = tea.NewProgram(lineModel{width: width}, tea.WithInput(nil), tea.WithOutput(out),
		tea.WithWindowSize(width, 24), tea.WithoutSignalHandler(), tea.WithoutCatchPanics())
	go func() { _, _ = d.program.Run(); close(d.done) }()
	return d
}

func (d *Display) Update(line string, width int) {
	d.program.Send(tea.WindowSizeMsg{Width: width, Height: 24})
	d.program.Send(lineMessage(line))
}

func (d *Display) Println(line string) { d.program.Println(line) }

func (d *Display) Close() {
	d.program.Send(closeMessage{})
	<-d.done
}

type lineMessage string
type closeMessage struct{}
type lineModel struct {
	line  string
	width int
}

func (m lineModel) Init() tea.Cmd { return nil }
func (m lineModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case lineMessage:
		m.line = string(msg)
	case tea.WindowSizeMsg:
		m.width = max(1, msg.Width)
	case closeMessage:
		m.line = ""
		return m, tea.Quit
	}
	return m, nil
}
func (m lineModel) View() tea.View {
	view := tea.NewView(fitLine(m.line, max(0, m.width-1)))
	view.DisableBracketedPasteMode = true
	return view
}

func fitLine(line string, width int) string {
	if i := strings.LastIndex(line, " ["); i >= 0 && ansi.StringWidth(line[i:]) < width {
		return ansi.Truncate(line[:i], width-ansi.StringWidth(line[i:]), "...") + line[i:]
	}
	return ansi.Truncate(line, max(0, width), strings.Repeat(".", min(3, max(0, width))))
}
