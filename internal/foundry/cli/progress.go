package cli

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/render"
	terminalprogress "github.com/conductor-oss/conductor-cli/internal/progress"
)

const progressHeartbeat = 10 * time.Second

type progress struct {
	mu                                 sync.Mutex
	out                                io.Writer
	terminal, enabled, stopped, paused bool
	step, line                         string
	started, printed, totalStarted     time.Time
	frame                              int
	width                              func() int
	stop, done                         chan struct{}
	program                            *terminalprogress.Display
}

func (a *app) resolveProgress(flagChanged bool) error {
	name := "--progress"
	if value, ok := a.env["FOUNDRY_PROGRESS"]; ok && value != "" && !flagChanged {
		a.progressSetting, name = value, "FOUNDRY_PROGRESS"
	}
	switch a.progressSetting {
	case "auto", "plain", "tty", "never":
		return nil
	default:
		return fault.New(2, name+" must be one of auto, plain, tty, never")
	}
}

func (a *app) newProgress() *progress {
	terminal, enabled := a.progressMode()
	p := &progress{out: a.streams.Err, terminal: terminal, enabled: enabled, width: a.progressWidth}
	if enabled {
		p.stop, p.done = make(chan struct{}), make(chan struct{})
		go p.animate()
	}
	return p
}

func (a *app) progressMode() (terminal, enabled bool) {
	terminal = a.streams.ErrTTY && !render.PlainTerminal(a.env["TERM"])
	automatic := terminal && !a.output.JSON && !a.output.CSV && a.output.Format == ""
	requested := a.verbose || a.logLevel <= slog.LevelInfo
	enabled = automatic || requested
	switch a.progressSetting {
	case "plain":
		terminal, enabled = false, true
	case "tty":
		terminal, enabled = true, true
	case "never":
		enabled = false
	}
	return terminal, enabled && !a.progressSuppressed()
}

func (a *app) progressWidth() int {
	width := a.streams.ErrWidth
	if a.streams.ErrWidthNow != nil {
		width = a.streams.ErrWidthNow()
	}
	if width > 0 {
		return width
	}
	return 80
}

func (a *app) progressSuppressed() bool {
	return a.quiet || a.noProgress || noProgressEnabled(a.env["NO_PROGRESS"])
}

func noProgressEnabled(value string) bool {
	return value != "" && value != "0" && value != "false"
}

func (p *progress) animate() {
	defer close(p.done)
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-p.stop:
			return
		case now := <-ticker.C:
			p.tick(now)
		}
	}
}

func (p *progress) tick(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.enabled || p.stopped || p.paused || p.line == "" {
		return
	}
	line := p.timedLine(now, true)
	if p.terminal {
		const frames = "|/-\\"
		p.draw(string(frames[p.frame%len(frames)]) + " " + line)
		p.frame++
	} else if now.Sub(p.printed) >= progressHeartbeat {
		_, _ = fmt.Fprintln(p.out, line)
		p.printed = now
	}
}

func (p *progress) event(e core.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.enabled || p.stopped {
		return
	}
	now := time.Now()
	if p.totalStarted.IsZero() {
		p.totalStarted = now
	}
	changed := e.Step != p.step
	if changed {
		p.retainStage(now)
		p.step, p.started = e.Step, now
	}
	p.paused = false
	p.line = render.Safe(e.Step, true) + ": " + render.Safe(e.Message, true)
	if e.Total > 0 {
		p.line += fmt.Sprintf(" %d/%d bytes", e.Done, e.Total)
	}
	if p.terminal {
		p.draw(p.timedLine(now, true))
		return
	}
	if e.Total > 0 && !changed && now.Sub(p.printed) < progressHeartbeat && e.Done < e.Total {
		return
	}
	_, _ = fmt.Fprintln(p.out, p.timedLine(now, true))
	p.printed = now
}

// Round boundaries relative to one origin so displayed stage durations sum to the total.
func (p *progress) elapsed(now time.Time) time.Duration {
	return max(0, now.Sub(p.totalStarted)).Round(time.Millisecond)
}

func (p *progress) timedLine(now time.Time, total bool) string {
	elapsed := p.elapsed(now)
	stage := max(0, elapsed-p.elapsed(p.started))
	if total {
		return fmt.Sprintf("%s [%.3fs elapsed, %.3fs total elapsed]", p.line, stage.Seconds(), elapsed.Seconds())
	}
	return fmt.Sprintf("%s [%.3fs elapsed]", p.line, stage.Seconds())
}

func (p *progress) retainStage(now time.Time) {
	if p.line == "" {
		return
	}
	p.println(p.timedLine(now, false))
}

func (p *progress) terminalWidth() int {
	if p.width != nil {
		if width := p.width(); width > 0 {
			return width
		}
	}
	return 80
}

func (p *progress) draw(line string) {
	width := p.terminalWidth()
	if p.program == nil {
		p.program = terminalprogress.NewDisplay(p.out, width)
	}
	p.program.Update(line, width)
}

func (p *progress) println(line string) {
	if p.program != nil {
		p.program.Println(line)
	} else {
		_, _ = fmt.Fprintln(p.out, line)
	}
}

// write prints a log line above progress.
func (p *progress) write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.program != nil {
		p.program.Println(strings.TrimSuffix(string(b), "\n"))
		return len(b), nil
	}
	return p.out.Write(b)
}

// pause suspends progress until the next event, leaving prompts undisturbed.
func (p *progress) pause() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paused = true
	p.clear()
}

// finish clears active progress without reporting successful completion.
func (p *progress) finish() { p.stopUpdates(false) }

func (p *progress) complete() { p.stopUpdates(true) }

func (p *progress) stopUpdates(completed bool) {
	p.mu.Lock()
	if !p.stopped {
		p.stopped = true
		if p.stop != nil {
			close(p.stop)
		}
		now := time.Now()
		p.clear()
		if completed && p.enabled && !p.paused && p.line != "" {
			p.retainStage(now)
			_, _ = fmt.Fprintf(p.out, "Total: %.3fs elapsed\n", p.elapsed(now).Seconds())
		}
	}
	p.mu.Unlock()
	if p.done != nil {
		<-p.done
	}
}

func (p *progress) clear() {
	if p.program == nil {
		return
	}
	p.program.Close()
	p.program = nil
}
