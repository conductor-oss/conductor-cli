package core

import (
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestLogsResolvesNameOnce(t *testing.T) {
	server := testutil.NewServer(t)
	api, err := foundry.New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	defer api.CloseIdleConnections()
	service := Service{API: api, Connection: config.Connection{Target: "default"}}
	var records []foundry.LogRecord
	err = service.Logs(t.Context(), Selector{Name: "demo"}, foundry.LogOptions{Tail: "all"}, func(item foundry.LogRecord) error { records = append(records, item); return nil }, func(foundry.LogWarning) error { return nil })
	if err != nil || len(records) != 2 {
		t.Fatalf("records %d: %v", len(records), err)
	}
	lookups := 0
	for _, request := range server.Log() {
		if strings.HasPrefix(request, "GET /api/v1/deployments?") {
			lookups++
		}
	}
	if lookups != 1 {
		t.Fatalf("name resolved %d times: %v", lookups, server.Log())
	}
}
