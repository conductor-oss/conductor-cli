package foundry

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestRequestsPreserveProxyPrefixAndIdentifier(t *testing.T) {
	for _, id := range []string{"id/part", "%2F", "..", "a b?#"} {
		t.Run(id, func(t *testing.T) {
			var received string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				received = r.URL.RequestURI()
				_ = json.NewEncoder(w).Encode(Accepted{RunID: "run"})
			}))
			defer server.Close()
			origin, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			root := testurl.New(*origin).EncodedProxy().String()
			endpoints := testutil.Foundry(t, root)
			client, err := New(endpoints.UnversionedAPI().String(), "")
			if err != nil {
				t.Fatal(err)
			}
			defer client.CloseIdleConnections()
			if _, err := client.StartDeployment(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			if want := endpoints.StartDeployment(id).RequestURI(); received != want {
				t.Fatalf("request URI = %q; want %q", received, want)
			}
		})
	}
}
