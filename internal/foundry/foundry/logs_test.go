package foundry

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

const testLog = `{"type":"log","timestamp":"2026-10-28T20:00:00.123Z","observedAt":"2026-10-28T20:00:00.123456789Z","message":"worker ready","stream":"stdout","source":{"id":"pod-opaque","container":"workload"}}` + "\n"

func TestLogProtocol(t *testing.T) {
	for _, tc := range []struct {
		name, body            string
		follow                bool
		count, warnings, exit int
	}{
		{"empty", "\n\r\n{\"type\":\"end\"}\n", false, 0, 0, 0},
		{"snapshot", testLog + `{"type":"end"}` + "\n", false, 1, 0, 0},
		{"warning continues", `{"type":"warning","code":"LOG_GAP","message":"gap"}` + "\n" + testLog + `{"type":"end"}`, false, 1, 1, 0},
		{"snapshot EOF", testLog, false, 1, 0, 1},
		{"follow EOF", testLog, true, 1, 0, 1},
		{"follow end", testLog + `{"type":"end"}`, true, 1, 0, 1},
		{"truncated", testLog + `{"type":"log"`, false, 1, 0, 1},
		{"malformed", testLog + "not JSON\n", false, 1, 0, 1},
		{"unknown", `{"type":"new"}`, false, 0, 0, 1},
		{"invalid time", strings.Replace(testLog, "2026-10-28T20:00:00.123Z", "bad", 1), false, 0, 0, 1},
		{"expired", testLog + `{"type":"error","code":"LOG_CREDENTIALS_EXPIRED"}`, true, 1, 0, 5},
		{"deleted", `{"type":"error","code":"LOG_RESOURCE_NOT_FOUND"}`, true, 0, 0, 3},
		{"limit", `{"type":"error","code":"LOG_LIMIT_EXCEEDED"}`, false, 0, 0, 2},
		{"unknown error", `{"type":"error","code":"FUTURE"}`, true, 0, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			count, warnings := 0, 0
			err := readLogs(t.Context(), strings.NewReader(tc.body), tc.follow, func(r LogRecord) error {
				count++
				if r.Timestamp != "2026-10-28T20:00:00.123Z" || r.ObservedAt != "2026-10-28T20:00:00.123456789Z" {
					t.Fatal(r)
				}
				return nil
			}, func(LogWarning) error { warnings++; return nil })
			exit := 0
			if err != nil {
				exit = fault.From(err).Exit
			}
			if count != tc.count || warnings != tc.warnings || exit != tc.exit {
				t.Fatalf("records=%d warnings=%d exit=%d err=%v", count, warnings, exit, err)
			}
		})
	}
}

func TestLogHTTPFragmentationAndOrder(t *testing.T) {
	second := strings.ReplaceAll(strings.ReplaceAll(testLog, "20:00:00.123Z", "19:00:00.001Z"), "pod-opaque", "another")
	large := strings.Replace(testLog, "worker ready", strings.Repeat("x", 100<<10), 1)
	body := testLog + second + second + large + `{"type":"end"}` + "\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != foundryurl.Paths().DeploymentLogs("id").Path || r.URL.Query().Get(foundryurl.QueryTail) != "100" || r.URL.Query().Get(foundryurl.QuerySince) != "1h" || r.URL.Query().Get(foundryurl.QueryFollow) != "false" || r.Header.Get("Accept") != logContentType || r.Header.Get("Authorization") != "Bearer token" {
			t.Errorf("request contract: %s", r.URL)
		}
		w.Header().Set("Content-Type", logContentType)
		for offset := 0; offset < len(body); offset += 37 {
			_, _ = io.WriteString(w, body[offset:min(offset+37, len(body))])
			w.(http.Flusher).Flush()
		}
	}))
	defer server.Close()
	client, _ := New(server.URL, "token")
	defer client.CloseIdleConnections()
	var messages []LogRecord
	err := client.StreamDeploymentLogs(t.Context(), "id", LogOptions{Tail: "100", Since: "1h"}, func(r LogRecord) error { messages = append(messages, r); return nil }, func(LogWarning) error { return nil })
	if err != nil || len(messages) != 4 {
		t.Fatalf("%d: %v", len(messages), err)
	}
	if messages[1].Timestamp != messages[2].Timestamp || messages[1].Source.ID != "another" || len(messages[3].Message) != 100<<10 {
		t.Fatal("order or payload changed")
	}
}

func TestLogRecordBound(t *testing.T) {
	body := strings.Replace(testLog, "worker ready", strings.Repeat("x", maxLogRecordBytes), 1)
	err := readLogs(t.Context(), strings.NewReader(body), false, func(LogRecord) error { t.Fatal("oversize record delivered"); return nil }, func(LogWarning) error { return nil })
	if err == nil {
		t.Fatal("unbounded record")
	}
}

func TestLogQuietCancellation(t *testing.T) {
	closed := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(closed)
		w.Header().Set("Content-Type", logContentType)
		_, _ = io.WriteString(w, testLog)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	timeouts := DefaultTimeouts()
	timeouts.Request = 100 * time.Millisecond
	client, _ := NewWithRetry(server.URL, "", timeouts, 0)
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	seen := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- client.StreamDeploymentLogs(ctx, "id", LogOptions{Tail: "0", Follow: true}, func(LogRecord) error { close(seen); return nil }, func(LogWarning) error { return nil })
	}()
	select {
	case <-seen:
	case <-time.After(2 * time.Second):
		t.Fatal("no first record")
	}
	select {
	case err := <-done:
		t.Fatalf("quiet stream closed: %v", err)
	case <-time.After(250 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("did not cancel")
	}
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("body not closed")
	}
}

func TestLogHeaderTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer server.Close()
	timeouts := DefaultTimeouts()
	timeouts.Request = 30 * time.Millisecond
	client, _ := NewWithRetry(server.URL, "", timeouts, 0)
	defer client.CloseIdleConnections()
	err := client.StreamDeploymentLogs(t.Context(), "id", LogOptions{Tail: "all"}, func(LogRecord) error { return nil }, func(LogWarning) error { return nil })
	if err == nil || fault.From(err).Exit != 7 {
		t.Fatalf("want timeout: %v", err)
	}
}

func TestLogRetriesOnlyBeforeStream(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(strconv.FormatBool(partial), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				n := calls.Add(1)
				if !partial && n == 1 {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				w.Header().Set("Content-Type", logContentType)
				_, _ = io.WriteString(w, testLog)
			}))
			defer server.Close()
			client, _ := New(server.URL, "")
			defer client.CloseIdleConnections()
			err := client.StreamDeploymentLogs(t.Context(), "id", LogOptions{Tail: "all"}, func(LogRecord) error { return nil }, func(LogWarning) error { return nil })
			want := int32(2)
			if partial {
				want = 1
			}
			if err == nil || calls.Load() != want {
				t.Fatalf("calls=%d error=%v", calls.Load(), err)
			}
		})
	}
}

func TestLogSinkFailureClosesResponse(t *testing.T) {
	sentinel := errors.New("writer failed")
	closed := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(closed)
		w.Header().Set("Content-Type", logContentType)
		_, _ = io.WriteString(w, testLog)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	client, _ := New(server.URL, "")
	defer client.CloseIdleConnections()
	err := client.StreamDeploymentLogs(t.Context(), "id", LogOptions{Tail: "all"}, func(LogRecord) error { return sentinel }, func(LogWarning) error { return nil })
	if !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("response not closed")
	}
}

func TestLogHTTPFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
		exit   int
	}{{401, "", 5}, {403, "", 5}, {404, "", 3}, {400, "LOG_LIMIT_EXCEEDED", 2}, {503, "LOG_UPSTREAM_UNAVAILABLE", 1}} {
		t.Run(strconv.Itoa(tc.status), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
				_ = json.NewEncoder(w).Encode(map[string]string{"code": tc.code})
			}))
			defer server.Close()
			client, _ := NewWithRetry(server.URL, "", DefaultTimeouts(), 0)
			defer client.CloseIdleConnections()
			err := client.StreamDeploymentLogs(t.Context(), "id", LogOptions{Tail: "all"}, func(LogRecord) error { return nil }, func(LogWarning) error { return nil })
			if err == nil || fault.From(err).Exit != tc.exit || calls.Load() != 1 {
				t.Fatalf("%v calls=%d", err, calls.Load())
			}
		})
	}
}

func TestLogSinceValidation(t *testing.T) {
	for _, value := range []string{"0", "1h30m", "1.5s", "1ms1us1µs1μs1ns", "0.1ns0.9ns", "9223372036854775807ns", "2026-10-28T20:00:00.123456789Z"} {
		if err := (LogOptions{Tail: "all", Since: value}).Validate(); err != nil {
			t.Errorf("%s: %v", value, err)
		}
	}
	for _, value := range []string{"+1h", ".5s", "1.s", "0.0000000001s", "9223372036854775808ns", "1d", "1h-2m", "1hfoo", "-0"} {
		if err := (LogOptions{Tail: "all", Since: value}).Validate(); err == nil {
			t.Errorf("accepted %s", value)
		}
	}
}

func TestLogMessageRequired(t *testing.T) {
	for _, value := range []string{"null", "123", "", `""`} {
		body := strings.Replace(testLog, `"message":"worker ready",`, `"message":`+value+`,`, 1)
		if value == "" {
			body = strings.Replace(testLog, `"message":"worker ready",`, "", 1)
		}
		body += `{"type":"end"}`
		err := readLogs(t.Context(), strings.NewReader(body), false, func(LogRecord) error { return nil }, func(LogWarning) error { return nil })
		if (err == nil) != (value == `""`) {
			t.Errorf("message %q: %v", value, err)
		}
	}
}

func TestLogIdleWatchdog(t *testing.T) {
	for _, heartbeats := range []bool{false, true} {
		t.Run(strconv.FormatBool(heartbeats), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", logContentType)
				w.(http.Flusher).Flush()
				if heartbeats {
					for range 8 {
						_, _ = io.WriteString(w, "\n")
						w.(http.Flusher).Flush()
						time.Sleep(15 * time.Millisecond)
					}
					_, _ = io.WriteString(w, `{"type":"end"}`+"\n")
					return
				}
				<-r.Context().Done()
			}))
			defer server.Close()
			timeouts := DefaultTimeouts()
			timeouts.LogIdle = 70 * time.Millisecond
			client, err := NewWithRetry(server.URL, "", timeouts, 2)
			if err != nil {
				t.Fatal(err)
			}
			defer client.CloseIdleConnections()
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			err = client.StreamDeploymentLogs(ctx, "id", LogOptions{Tail: "all"}, func(LogRecord) error { return nil }, func(LogWarning) error { return nil })
			if heartbeats && err != nil {
				t.Fatal(err)
			}
			if !heartbeats && (err == nil || fault.From(err).Exit != 7 || !strings.Contains(err.Error(), "heartbeat")) {
				t.Fatalf("want idle timeout: %v", err)
			}
			if calls.Load() != 1 {
				t.Fatal("accepted stream was reconnected")
			}
		})
	}
}
