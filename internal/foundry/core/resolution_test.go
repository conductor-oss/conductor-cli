package core

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestNameLookupFiltersSingleAndBatchRequests(t *testing.T) {
	const name = `demo*?\_%`
	var requests atomic.Int32
	s := literalNameLookupService(t, name, &requests)
	ctx := context.Background()
	id, err := s.Resolve(ctx, Selector{Name: name})
	if err != nil || id != testutil.DeploymentID || requests.Load() != 1 {
		t.Fatalf("single lookup: id=%s err=%v requests=%d", id, err, requests.Load())
	}
	refs := []Selector{{Name: name}, {Name: name}, {Name: "missing"}, {Name: "missing"}, {ID: testutil.DeploymentID}, {Name: " "}}
	batch, err := s.ForBatch(ctx, refs)
	if err != nil {
		t.Fatal(err)
	}
	for i, wantExit := range []int{0, 0, 3, 3, 0, 2} {
		id, err := batch.Resolve(ctx, refs[i])
		exit := 0
		if err != nil {
			exit = fault.From(err).Exit
		}
		if exit != wantExit || (exit == 0 && id != testutil.DeploymentID) {
			t.Fatalf("batch lookup %d: id=%s err=%v", i, id, err)
		}
	}
	if requests.Load() != 3 {
		t.Fatalf("expected one request per distinct valid name, got %d", requests.Load())
	}
}

func literalNameLookupService(t *testing.T, name string, requests *atomic.Int32) *Service {
	t.Helper()
	return service(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		query := r.URL.Query()
		if r.URL.Path != foundryurl.Paths().Deployments().EscapedPath() || query.Has(foundryurl.QueryKind) || query.Has(foundryurl.QueryIgnoreCase) {
			t.Errorf("unexpected request: %s", r.URL)
		}
		items := []foundry.Deployment{}
		switch query.Get(foundryurl.QueryName) {
		case `demo\*\?\\_%`:
			items = append(items, foundry.Deployment{ID: testutil.DeploymentID, Name: name, Kind: "TOOL"})
		case "missing":
		default:
			t.Errorf("unexpected name filter: %s", r.URL)
		}
		_ = json.NewEncoder(w).Encode(foundry.Page[foundry.Deployment]{Items: items})
	})
}

func TestListRejectsInvalidStatusBeforeAPIUsage(t *testing.T) {
	s := &Service{}
	_, err := s.List(context.Background(), ListRequest{Status: "invalid"})
	if err == nil || fault.From(err).Exit != 2 {
		t.Fatalf("invalid status: %v", err)
	}
}
