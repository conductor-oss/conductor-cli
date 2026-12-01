package cli

import (
	"context"
	"io"
	"time"

	"github.com/cli/browser"
)

func init() {
	// Browser helpers must not mix process output with JSON or shell exports.
	browser.Stdout, browser.Stderr = io.Discard, io.Discard
}

// openBrowser delegates default-browser selection to github.com/cli/browser:
// xdg-open on Linux (with fallback launchers), open on macOS, and ShellExecute
// on Windows. Keep platform dispatch in the library so OS preferences apply.
func openBrowser(ctx context.Context, link string) error {
	done := make(chan error, 1)
	go func() { done <- browser.OpenURL(link) }()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		// Some launchers wait until the browser closes; approval polling must continue.
		return nil
	}
}
