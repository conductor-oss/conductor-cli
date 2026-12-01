package urlutil_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func TestParseBase(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{" HTTPS://EXAMPLE.COM/proxy/// ", "https://example.com/proxy"},
		{"http://127.0.0.1:8080/", "http://127.0.0.1:8080"},
		{"http://[::1]:8080/", "http://[::1]:8080"},
		{"https://example.com/team%2Fblue/%25/", "https://example.com/team%2Fblue/%25"},
		{"https://example.com/prefix%2F", "https://example.com/prefix%2F"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, err := urlutil.ParseBase(tc.input)
			if err != nil || got.String() != tc.want {
				t.Fatalf("ParseBase() = %q, %v; want %q", got.String(), err, tc.want)
			}
		})
	}
}

func TestParseBaseRejectsInvalidURLs(t *testing.T) {
	for _, input := range []string{
		"", "/relative", "//example.com", "https:", "https:opaque", "https://:8080",
		"ftp://example.com", "file:///tmp/file", "https://user:secret@example.com",
		"https://example.com?secret=hidden", "https://example.com?",
		"https://example.com#fragment", "https://example.com#", "https://example.com/%zz",
		"https://example.com:invalid", "https://exa mple.com", "https://example.com/bad\npath",
	} {
		t.Run(input, func(t *testing.T) {
			_, err := urlutil.ParseBase(input)
			if err == nil {
				t.Fatal("accepted invalid base")
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "hidden") {
				t.Fatalf("error exposes URL credentials or query: %v", err)
			}
		})
	}
}

func TestJoinEscapesSegments(t *testing.T) {
	base, err := urlutil.ParseBase("https://example.com/proxy%2Ftenant")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ segment, want string }{
		{"id/part", "/proxy%2Ftenant/items/id%2Fpart/action"},
		{"a b?#%", "/proxy%2Ftenant/items/a%20b%3F%23%25/action"},
		{"%2F", "/proxy%2Ftenant/items/%252F/action"},
		{"..", "/proxy%2Ftenant/items/%2E%2E/action"},
		{".", "/proxy%2Ftenant/items/%2E/action"},
		{"../outside", "/proxy%2Ftenant/items/..%2Foutside/action"},
		{"café", "/proxy%2Ftenant/items/caf%C3%A9/action"},
		{"//other.example", "/proxy%2Ftenant/items/%2F%2Fother.example/action"},
	} {
		t.Run(tc.segment, func(t *testing.T) {
			target := urlutil.Join(base, "items", tc.segment, "action")
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target.String(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if req.URL.RequestURI() != tc.want || req.URL.Host != "example.com" {
				t.Fatalf("request URL = %s; want path %s on original host", req.URL, tc.want)
			}
		})
	}
	if base.String() != "https://example.com/proxy%2Ftenant" {
		t.Fatalf("Join changed base: %s", &base)
	}
}

func TestJoinWithoutServer(t *testing.T) {
	if got := urlutil.Join(url.URL{}, "items", "id/part").String(); got != "/items/id%2Fpart" {
		t.Fatalf("path = %q", got)
	}
}

func TestWithQuery(t *testing.T) {
	base := urlutil.Join(url.URL{Scheme: urlutil.HTTP, Host: "[::1]:8080"}, "items")
	query := url.Values{"name": {"a/b &?+#%"}, "tag": {"first", "second"}}
	target := urlutil.WithQuery(base, query)
	want := "http://[::1]:8080/items?name=a%2Fb+%26%3F%2B%23%25&tag=first&tag=second"
	if target.String() != want {
		t.Fatalf("WithQuery() = %q; want %q", target, want)
	}
	query.Set("name", "changed")
	if target.String() != want || base.RawQuery != "" {
		t.Fatal("query or base mutation affected another URL")
	}
	if got := urlutil.WithQuery(target, nil).String(); got != base.String() {
		t.Fatalf("cleared query = %q; want %q", got, base)
	}
}

func TestAppendPath(t *testing.T) {
	base, err := urlutil.ParseBase("https://example.com/team%2Fone")
	if err != nil {
		t.Fatal(err)
	}
	got, err := urlutil.AppendPath(base, "/items/a%2Fb?after=a%2Bb&tag=one&tag=two")
	want := "https://example.com/team%2Fone/items/a%2Fb?after=a%2Bb&tag=one&tag=two"
	if err != nil || got.String() != want {
		t.Fatalf("AppendPath() = %v, %v; want %s", got, err, want)
	}
	for _, route := range []string{"https://other.example/items", "//other.example/items", "/items#fragment", "/items#", "/bad%zz"} {
		if _, err := urlutil.AppendPath(base, route); err == nil {
			t.Errorf("accepted invalid route %q", route)
		}
	}
	if base.String() != "https://example.com/team%2Fone" {
		t.Fatalf("AppendPath changed base: %s", &base)
	}
}

func TestPathPrefix(t *testing.T) {
	for _, input := range []string{"/items/id%2Fpart", "/items/id%2Fpart/"} {
		u, err := url.Parse(input)
		if err != nil {
			t.Fatal(err)
		}
		if got := urlutil.PathPrefix(u); got != "/items/id%2Fpart/" {
			t.Fatalf("PathPrefix(%q) = %q", input, got)
		}
	}
}

func TestAppendRoute(t *testing.T) {
	base := url.URL{Scheme: urlutil.HTTPS, Host: "example.com", Path: "/team/one", RawPath: "/team%2Fone"}
	route := url.URL{Path: "/items/a/b", RawPath: "/items/a%2Fb", RawQuery: "tag=one&tag=two"}
	originalBase, originalRoute := base, route
	got, err := urlutil.AppendRoute(base, &route)
	if err != nil || got.String() != "https://example.com/team%2Fone/items/a%2Fb?tag=one&tag=two" {
		t.Fatalf("AppendRoute() = %v, %v", got, err)
	}
	if base != originalBase || route != originalRoute {
		t.Fatal("AppendRoute changed an input URL")
	}
	for _, invalid := range []url.URL{
		{Scheme: urlutil.HTTPS, Host: "other.example"},
		{Host: "other.example"},
		{User: url.User("user")},
		{Opaque: "opaque"},
		{Fragment: "fragment"},
	} {
		if _, err := urlutil.AppendRoute(base, &invalid); err == nil {
			t.Errorf("accepted invalid route %s", &invalid)
		}
	}
}
