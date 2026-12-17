package testutil

import (
	"net/url"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func URL(t testing.TB, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func Foundry(t testing.TB, base string) foundryurl.Endpoints {
	t.Helper()
	if base == "" {
		return foundryurl.Paths()
	}
	endpoints, err := foundryurl.New(base)
	if err != nil {
		t.Fatal(err)
	}
	return endpoints
}

// AppendPath retains a server or fixture prefix when adding an escaped route.
func AppendPath(t testing.TB, base, path string) string {
	t.Helper()
	u := URL(t, base)
	target, err := urlutil.AppendPath(*u, path)
	if err != nil {
		t.Fatal(err)
	}
	return target.String()
}
