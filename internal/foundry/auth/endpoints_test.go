package auth

import (
	"context"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func TestEndpointDefaultChangesOnlyAfterSuccess(t *testing.T) {
	dirs := stateDirs(t)
	f := newFakeResolver(dirs)
	store := mustStore(t, dirs)
	endpoint := urlutil.Origin(urlutil.HTTPS, testurl.FoundryHost).String()
	for i, key := range []string{"first", "second"} {
		_, err := store.write(record{Version: recordVersion, Issuer: issuer, KeyID: key, Token: jwt(f.now.Add(time.Hour), int32(i)), FoundryURLs: map[string]time.Time{endpoint: f.now.Add(time.Duration(i) * time.Second)}})
		if err != nil {
			t.Fatal(err)
		}
	}
	first := mustResolve(t, f.Resolver, config.Auth{KeyID: "first", FoundryURL: endpoint})
	if got := mustResolve(t, f.Resolver, config.Auth{FoundryURL: endpoint}).Identity().KeyID; got != "second" {
		t.Fatal(got)
	}
	f.now = f.now.Add(time.Minute)
	first.Authenticated(context.Background())
	if got := mustResolve(t, f.Resolver, config.Auth{FoundryURL: endpoint}).Identity().KeyID; got != "first" {
		t.Fatal(got)
	}
}
