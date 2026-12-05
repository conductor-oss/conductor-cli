package foundry

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

func TestFindRunsAcrossAscendingPages(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != foundryurl.Paths().Runs().EscapedPath() || r.URL.Query().Get(foundryurl.QueryResourceID) != "deployment" || r.URL.Query().Get(foundryurl.QueryLimit) != "37" {
			t.Errorf("request: %s", r.URL)
		}
		switch r.URL.Query().Get(foundryurl.QueryAfter) {
		case "":
			_, _ = fmt.Fprint(w, `{"items":[{"runId":"old","createdAt":"2026-10-01T00:00:00Z"}],"nextCursor":"next"}`)
		case "next":
			_, _ = fmt.Fprint(w, `{"items":[{"runId":"new","createdAt":"2026-10-02T00:00:00Z"}]}`)
		default:
			t.Errorf("cursor: %s", r.URL)
		}
	}))
	defer server.Close()
	client, err := New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	client.PageSize = 37
	runs, err := client.FindRuns(context.Background(), "deployment", "")
	if err != nil || len(runs) != 2 || runs[0].RunID != "old" || runs[1].RunID != "new" || requests != 2 {
		t.Fatalf("runs=%+v requests=%d err=%v", runs, requests, err)
	}
}
