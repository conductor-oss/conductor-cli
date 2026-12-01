package lokiurl_test

import (
	"net/url"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/lokiurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func TestQueryRange(t *testing.T) {
	for _, base := range []string{"http://[::1]:3100/proxy%2Ftenant", "http://[::1]:3100/proxy%2Ftenant/"} {
		e, err := lokiurl.New(base)
		if err != nil {
			t.Fatal(err)
		}
		query := url.Values{lokiurl.QueryExpression: {`{app="worker"} |= "a&b+c"`}, lokiurl.QuerySince: {"1h"}, lokiurl.QueryLimit: {"1"}}
		target := urlutil.WithQuery(e.QueryRange(), query)
		want := "http://[::1]:3100/proxy%2Ftenant/loki/api/v1/query_range?limit=1&query=%7Bapp%3D%22worker%22%7D+%7C%3D+%22a%26b%2Bc%22&since=1h"
		if target.String() != want {
			t.Fatalf("QueryRange() with query = %q; want %q", target, want)
		}
		if e.QueryRange().RawQuery != "" {
			t.Fatal("query modified the endpoint base")
		}
	}
	if _, err := lokiurl.New("http://user:secret@localhost:3100"); err == nil {
		t.Fatal("accepted a base with credentials")
	}
}
