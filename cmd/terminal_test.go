//go:build linux || darwin

package cmd

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/testutil"
)

func TestTerminalHelp(t *testing.T) {
	t.Parallel()
	p := startTerminal(t, "workflow", "--help")
	visible := testutil.Screen(p.finish(t, 0))
	for _, want := range []string{"USAGE", "conductor workflow", "COMMANDS", "get", "delete"} {
		if !strings.Contains(visible, want) {
			t.Errorf("terminal help missing %q: %q", want, visible)
		}
	}
}

func TestTerminalDeletionConfirmation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, input, result string
		requests            int32
	}{
		{"declined", "n\n", "Deletion cancelled", 0},
		{"default decline", "\n", "Deletion cancelled", 0},
		{"confirmed", "yes\n", "deleted successfully", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != http.MethodDelete || r.URL.Path != "/api/metadata/workflow/demo/1" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			t.Cleanup(server.Close)
			p := startTerminal(t, "--server", server.URL, "workflow", "delete", "demo", "1")
			p.until(t, "(y/N): ")
			p.requireQuiet(t, 100*time.Millisecond)
			if requests.Load() != 0 {
				t.Fatal("server was called before confirmation")
			}
			if _, err := p.file.WriteString(tc.input); err != nil {
				t.Fatal(err)
			}
			visible := testutil.Screen(p.finish(t, 0))
			if !strings.Contains(visible, "workflow 'demo version 1'") || !strings.Contains(visible, tc.result) {
				t.Fatalf("missing confirmation or result: %q", visible)
			}
			if got := requests.Load(); got != tc.requests {
				t.Fatalf("server received %d requests, want %d", got, tc.requests)
			}
		})
	}
}
