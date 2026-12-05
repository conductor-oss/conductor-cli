package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

func TestPageSize(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		valid       bool
	}{
		{"default", "", true}, {"minimum", "1", true}, {"custom", "37", true}, {"maximum", "100", true},
		{"zero", "0", false}, {"negative", "-1", false}, {"too large", "101", false}, {"invalid", "abc", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var pages atomic.Int32
			server := httptest.NewServer(pageSizeHandler(t, tc.value, tc.valid, &pages))
			defer server.Close()
			args := []string{"list", "--json"}
			if tc.value != "" {
				args = append(args, "--page-size="+tc.value)
			}
			code, out, stderr := invoke(t, server.URL, args, "")
			if !tc.valid {
				if code != 2 || pages.Load() != 0 {
					t.Fatalf("code=%d pages=%d stderr=%s", code, pages.Load(), stderr)
				}
				return
			}
			var items []core.Sandbox
			if code != 0 || json.Unmarshal([]byte(out), &items) != nil || len(items) != 2 || pages.Load() != 2 {
				t.Fatalf("code=%d pages=%d stdout=%s stderr=%s", code, pages.Load(), out, stderr)
			}
		})
	}
}

func TestPageSizeDiscovery(t *testing.T) {
	for _, args := range [][]string{
		{"--help"}, {"list", "--help"}, {"runs", "list", "--help"},
		{"--page-size=37", "list", "--help"},
		{"__complete", "list", "--"},
	} {
		code, out, stderr := invoke(t, "", args, "")
		if code != 0 || !strings.Contains(out, "--page-size") {
			t.Fatalf("args=%v code=%d stdout=%s stderr=%s", args, code, out, stderr)
		}
	}
}

func pageSizeHandler(t *testing.T, limit string, valid bool, pages *atomic.Int32) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		if !valid {
			t.Error("invalid page size sent a request")
		}
		if r.URL.Path == foundryurl.Paths().Runs().EscapedPath() {
			t.Error("list fetched run history")
			_, _ = w.Write([]byte(`{"items":[]}`))
			return
		}
		if got := r.URL.Query().Get(foundryurl.QueryLimit); got != limit || (limit == "" && r.URL.Query().Has(foundryurl.QueryLimit)) {
			t.Errorf("limit=%q, want %q", got, limit)
		}
		pages.Add(1)
		if r.URL.Query().Get(foundryurl.QueryAfter) == "" {
			_, _ = w.Write([]byte(`{"items":[{"id":"first","name":"first","kind":"WORKER"}],"nextCursor":"second"}`))
		} else {
			if r.URL.Query().Get(foundryurl.QueryAfter) != "second" {
				t.Error("wrong cursor")
			}
			_, _ = w.Write([]byte(`{"items":[{"id":"second","name":"second","kind":"WORKER"}]}`))
		}
	}
}
