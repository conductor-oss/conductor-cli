//go:build linux || darwin

package integration

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

const binaryLogLine = `{"type":"log","timestamp":"2026-10-28T20:00:00.123Z","message":"first record","source":{"id":"opaque"}}` + "\n"

func TestLogBinaryIncremental(t *testing.T) {
	binary := buildBinary(t)
	for _, flags := range [][]string{{}, {"--json"}, {"--csv"}, {"--format", "{{.message}}"}} {
		t.Run(strings.Join(flags, " "), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/x-ndjson")
				_, _ = io.WriteString(w, binaryLogLine)
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			args := append([]string{"logs", "--identifier", testutil.DeploymentID, "-f"}, flags...)
			cmd := exec.CommandContext(ctx, binary, append([]string{"deployments"}, args...)...)
			cmd.Env = binaryEnv(t, server.URL)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err = cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = cmd.Process.Kill() })
			seen := make(chan bool, 1)
			go func() {
				scanner := bufio.NewScanner(out)
				for scanner.Scan() {
					if strings.Contains(scanner.Text(), "first record") {
						seen <- true
						return
					}
				}
				seen <- false
			}()
			select {
			case ok := <-seen:
				if !ok {
					t.Fatal("no first record")
				}
			case <-ctx.Done():
				t.Fatal("record buffered until close")
			}
			if err = cmd.Process.Signal(os.Interrupt); err != nil {
				t.Fatal(err)
			}
			err = cmd.Wait()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 130 || stderr.Len() != 0 {
				t.Fatalf("interrupt: %v %s", err, stderr.String())
			}
		})
	}
}

func TestLogBinaryClosedPipe(t *testing.T) {
	binary := buildBinary(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = io.WriteString(w, binaryLogLine)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_ = reader.Close()
	defer func() { _ = writer.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "deployments", "logs", "--identifier", testutil.DeploymentID, "-f")
	cmd.Env = binaryEnv(t, server.URL)
	cmd.Stdout = writer
	cmd.Stderr = io.Discard
	if err = cmd.Run(); err != nil {
		t.Fatalf("broken pipe: %v", err)
	}
}
