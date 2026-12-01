package core

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestPollingHonorsRetryAfter(t *testing.T) {
	var polls atomic.Int32
	var previous time.Time
	s := service(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "1")
		if r.Method == http.MethodPost {
			previous = time.Now()
			respond(t, w, "accepted")
			return
		}
		if elapsed := time.Since(previous); elapsed < time.Second {
			t.Errorf("polled after %s, before Retry-After elapsed", elapsed)
		}
		previous = time.Now()
		state := "RUNNING"
		if polls.Add(1) == 2 {
			state = "SUCCEEDED"
		}
		_ = json.NewEncoder(w).Encode(foundry.Run{RunID: testutil.RunID, State: state})
	})
	result, err := s.Start(context.Background(), Selector{ID: testutil.DeploymentID}, WaitPolicy{Enabled: true, Timeout: 10 * time.Second})
	if err != nil || result.State != "SUCCEEDED" || polls.Load() != 2 {
		t.Fatalf("result=%+v polls=%d err=%v", result, polls.Load(), err)
	}
	data, err := json.Marshal(result)
	if err != nil || strings.Contains(string(data), "PollAfter") {
		t.Fatalf("polling metadata leaked: %s, %v", data, err)
	}
}

func TestRetryAfterRespectsWaitPolicy(t *testing.T) {
	for _, tc := range []struct {
		name    string
		wait    bool
		cancel  bool
		monitor bool
	}{
		{name: "acceptance timeout", wait: true},
		{name: "no wait"},
		{name: "cancel acceptance timeout", wait: true, cancel: true},
		{name: "cancel no wait", cancel: true},
		{name: "monitor timeout", wait: true, monitor: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var polls atomic.Int32
			s := service(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "60")
				if r.Method == http.MethodPost {
					respond(t, w, "accepted")
					return
				}
				polls.Add(1)
				_ = json.NewEncoder(w).Encode(foundry.Run{RunID: testutil.RunID, State: "RUNNING"})
			})
			policy := WaitPolicy{Enabled: tc.wait, Timeout: 50 * time.Millisecond}
			var err error
			switch {
			case tc.monitor:
				_, err = s.Run(t.Context(), testutil.RunID, true, policy)
			case tc.cancel:
				_, err = s.CancelRun(t.Context(), testutil.RunID, policy)
			default:
				_, err = s.Start(t.Context(), Selector{ID: testutil.DeploymentID}, policy)
			}
			if tc.wait && (err == nil || fault.From(err).Exit != 7) || !tc.wait && err != nil {
				t.Fatalf("err=%v", err)
			}
			want := int32(0)
			if tc.monitor {
				want = 1
			}
			if polls.Load() != want {
				t.Fatalf("polls=%d, want %d", polls.Load(), want)
			}
		})
	}
}
