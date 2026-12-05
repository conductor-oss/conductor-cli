package testurl_test

import (
	"net/url"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
)

func TestRoutes(t *testing.T) {
	e := testurl.Paths()
	for _, tc := range []struct {
		got  *url.URL
		want string
	}{
		{e.Proxy(), "/proxy"},
		{e.EncodedProxy(), "/team%2Fone"},
		{e.Contract("a/b"), "/contract/a%2Fb"},
		{e.Workspace("a/b"), "/workspace/a%2Fb"},
		{e.WorkerAuth("a/b"), "/worker-auth/a%2Fb"},
		{e.Busy("a/b"), "/busy/a%2Fb"},
		{e.Storage(), "/storage"},
		{e.Upload(), "/storage/upload"},
		{e.UploadTicket("a/b"), "/storage/upload/a%2Fb"},
		{e.Archive(), "/bucket/app.zip"},
		{e.StaleUpload(), "/stale"},
		{e.FreshUpload(), "/fresh"},
		{testurl.StorageOrigin(), "https://storage.example"},
	} {
		if tc.got.String() != tc.want {
			t.Errorf("URL = %q; want %q", tc.got, tc.want)
		}
	}
}

func TestPrefixPreserved(t *testing.T) {
	base, err := url.Parse("http://localhost:8089/team%2Fone/")
	if err != nil {
		t.Fatal(err)
	}
	e := testurl.New(*base)
	e.Proxy().Path = "/changed"
	if got := e.Upload().String(); got != "http://localhost:8089/team%2Fone/storage/upload" {
		t.Fatalf("Upload() = %q", got)
	}
	if base.String() != "http://localhost:8089/team%2Fone/" {
		t.Fatalf("base changed: %s", base)
	}
}
