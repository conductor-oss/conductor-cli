//go:build linux || darwin

package cmd

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

// Reads and Wait run independently so hung commands are bounded even when a
// terminal never closes. Cleanup joins both goroutines, including after Fatal.
type terminalSession struct {
	ctx                context.Context
	cmd                *exec.Cmd
	file               *os.File
	chunks             chan string
	readDone, waitDone chan struct{}
	readErr, waitErr   error
	raw                strings.Builder
}

func startTerminal(t *testing.T, args ...string) *terminalSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	cmd := cliCommand(t, args...)
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 40, Cols: 140})
	if err != nil {
		t.Fatal(err)
	}
	p := &terminalSession{ctx: ctx, cmd: cmd, file: f, chunks: make(chan string, 16), readDone: make(chan struct{}), waitDone: make(chan struct{})}
	go func() { p.waitErr = cmd.Wait(); close(p.waitDone) }()
	// Nonblocking mode lets Close interrupt a PTY read on Linux and macOS.
	err = syscall.SetNonblock(int(f.Fd()), true)
	go p.read()
	t.Cleanup(func() {
		cancel()
		_ = cmd.Process.Kill()
		_ = f.Close()
		<-p.waitDone
		<-p.readDone
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *terminalSession) read() {
	defer close(p.readDone)
	defer close(p.chunks)
	buffer := make([]byte, 4096)
	for {
		n, err := p.file.Read(buffer)
		if n > 0 {
			select {
			case p.chunks <- string(buffer[:n]):
			case <-p.ctx.Done():
				return
			}
		}
		if err != nil {
			p.readErr = err
			return
		}
	}
}

func (p *terminalSession) next(t *testing.T) bool {
	t.Helper()
	select {
	case chunk, ok := <-p.chunks:
		p.raw.WriteString(chunk)
		return ok
	case <-p.ctx.Done():
		t.Fatalf("terminal command hung: %q", p.raw.String())
		return false
	}
}

func (p *terminalSession) until(t *testing.T, text string) {
	t.Helper()
	for !strings.Contains(p.raw.String(), text) {
		if !p.next(t) {
			t.Fatalf("terminal closed before %q: %q", text, p.raw.String())
		}
	}
}

func (p *terminalSession) requireQuiet(t *testing.T, duration time.Duration) {
	t.Helper()
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case chunk := <-p.chunks:
		t.Fatalf("terminal changed or exited during confirmation: %q", chunk)
	case <-p.ctx.Done():
		t.Fatal("terminal timed out during confirmation")
	case <-timer.C:
	}
}

func (p *terminalSession) finish(t *testing.T, want int) string {
	t.Helper()
	for p.next(t) {
	}
	select {
	case <-p.waitDone:
	case <-p.ctx.Done():
		t.Fatal("process did not exit after terminal closed")
	}
	// Linux reports EIO when the terminal slave closes; macOS commonly reports EOF.
	if !errors.Is(p.readErr, io.EOF) && !errors.Is(p.readErr, syscall.EIO) {
		t.Fatalf("terminal read: %v", p.readErr)
	}
	var exit *exec.ExitError
	if p.waitErr != nil && !errors.As(p.waitErr, &exit) {
		t.Fatal(p.waitErr)
	}
	if code := p.cmd.ProcessState.ExitCode(); code != want {
		t.Fatalf("exit %d, want %d: %q", code, want, p.raw.String())
	}
	return p.raw.String()
}
