package wiremockurl_test

import (
	"net/url"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/wiremockurl"
)

func TestRoutes(t *testing.T) {
	e := wiremockurl.Paths()
	for _, tc := range []struct {
		got  *url.URL
		want string
	}{
		{e.Root(), "/"},
		{e.Admin(), "/__admin"},
		{e.Health(), "/__admin/health"},
		{e.Mappings(), "/__admin/mappings"},
		{e.Mapping("id/part"), "/__admin/mappings/id%2Fpart"},
		{e.Requests(), "/__admin/requests"},
		{e.RemoveRequests(), "/__admin/requests/remove"},
		{e.CountRequests(), "/__admin/requests/count"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			if tc.got.String() != tc.want {
				t.Fatalf("URL = %q; want %q", tc.got, tc.want)
			}
		})
	}
}

func TestEndpointBases(t *testing.T) {
	for _, tc := range []struct{ base, want string }{
		{"http://127.0.0.1:8089", "http://127.0.0.1:8089/__admin/health"},
		{"http://[::1]:8089/", "http://[::1]:8089/__admin/health"},
		{" HTTPS://MOCK.example/proxy/// ", "https://mock.example/proxy/__admin/health"},
		{"https://mock.example/api", "https://mock.example/api/__admin/health"},
		{"https://mock.example/team%2Fone", "https://mock.example/team%2Fone/__admin/health"},
	} {
		t.Run(tc.base, func(t *testing.T) {
			e, err := wiremockurl.New(tc.base)
			if err != nil {
				t.Fatal(err)
			}
			e.Admin().Path = "/changed"
			if got := e.Health().String(); got != tc.want {
				t.Fatalf("Health() = %q; want %q", got, tc.want)
			}
		})
	}
}

func TestInvalidBase(t *testing.T) {
	if _, err := wiremockurl.New("http://user:secret@localhost:8089"); err == nil {
		t.Fatal("accepted a base with credentials")
	}
}
