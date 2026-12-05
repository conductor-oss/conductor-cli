package conductorurl_test

import (
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/conductorurl"
)

func TestEndpointBases(t *testing.T) {
	for _, base := range []string{"http://localhost:8080/proxy%2Ftenant/api", "http://localhost:8080/proxy%2Ftenant/api/"} {
		e, err := conductorurl.New(base)
		if err != nil {
			t.Fatal(err)
		}
		if got := e.User("a/b+test@example.com").String(); got != "http://localhost:8080/proxy%2Ftenant/api/users/a%2Fb+test@example.com" {
			t.Fatalf("User() = %q", got)
		}
		e.User("other").Path = "/changed"
		if got := e.Token().String(); got != "http://localhost:8080/proxy%2Ftenant/api/token" {
			t.Fatalf("Token() = %q", got)
		}
	}
	if _, err := conductorurl.New("http://localhost:8080/api?token=secret"); err == nil {
		t.Fatal("accepted a base with a query")
	}
}
