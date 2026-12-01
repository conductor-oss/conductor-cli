package foundry

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func TestV1Errors(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   int
	}{
		{404, `{"code":"NOT_FOUND","detail":"No matching resource"}`, 3},
		{404, `{"code":"NOT_FOUND","detail":"Not found","traceId":"trace"}`, 3},
		{400, `{"code":"NAME_UNAVAILABLE","category":"CONFLICT","message":"Name is reserved"}`, 4},
		{400, `{"code":"INVALID_REQUEST","category":"VALIDATION"}`, 2},
		{400, `{"code":"UNSUPPORTED","category":"CAPABILITY","retryable":false}`, 6},
		{405, `{}`, 1}, {401, `{}`, 5}, {403, `{}`, 5}, {409, `{}`, 4}, {500, `{}`, 1}, {500, `{"code":"NOT_IMPLEMENTED","message":"not implemented"}`, 6},
	}
	for _, c := range cases {
		r := &http.Response{StatusCode: c.status, Body: io.NopCloser(strings.NewReader(c.body))}
		err := decode(context.Background(), r, nil)
		if fault.From(err).Exit != c.want {
			t.Fatalf("status %d: %v", c.status, err)
		}
	}
}

func TestConfiguredTimeouts(t *testing.T) {
	timeouts := Timeouts{Request: 250 * time.Millisecond, Connect: 125 * time.Millisecond, UploadIdle: 75 * time.Millisecond}
	client, err := NewWithTimeouts(urlutil.Origin(urlutil.HTTP, testurl.Localhost).String(), "", timeouts)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	if client.httpClient.Timeout != timeouts.Request || client.timeouts != timeouts {
		t.Fatalf("timeouts not installed: %+v", client.timeouts)
	}
	for _, value := range []Timeouts{{}, {Request: -time.Second, Connect: time.Second, UploadIdle: time.Second}} {
		if _, err := NewWithTimeouts(urlutil.Origin(urlutil.HTTP, testurl.Localhost).String(), "", value); err == nil {
			t.Fatalf("accepted invalid timeouts: %+v", value)
		}
	}
}

func TestRequestTimeoutApplies(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	timeouts := DefaultTimeouts()
	timeouts.Request = 25 * time.Millisecond
	client, err := NewWithTimeouts(server.URL, "", timeouts)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	if err := client.do(context.Background(), http.MethodPost, foundryurl.Paths().Deployments(), nil, nil, nil); err == nil {
		t.Fatal("request exceeded the configured timeout")
	}
}
func TestRetryOnlyReads(t *testing.T) {
	for _, method := range []string{"GET", "POST", "PUT", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			var count atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				count.Add(1)
				w.WriteHeader(http.StatusServiceUnavailable)
			}))
			defer server.Close()
			c, err := New(server.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseIdleConnections()
			if err = c.do(context.Background(), method, foundryurl.Paths().Deployments(), nil, nil, nil); err == nil {
				t.Fatal("accepted failure")
			}
			want := int32(1)
			if method == "GET" {
				want = 3
			}
			if count.Load() != want {
				t.Fatalf("attempts=%d", count.Load())
			}
		})
	}
}

func TestConfiguredRetryAttempts(t *testing.T) {
	for _, retry := range []int{0, 3} {
		attempts := retry + 1
		t.Run(strconv.Itoa(retry), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if int(calls.Add(1)) < attempts {
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				_, _ = io.WriteString(w, `{}`)
			}))
			defer server.Close()
			c, err := NewWithRetry(server.URL, "", DefaultTimeouts(), retry)
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseIdleConnections()
			var result map[string]any
			if err := c.do(context.Background(), http.MethodGet, foundryurl.Paths().UnversionedAPI(), nil, nil, &result); err != nil || int(calls.Load()) != attempts {
				t.Fatalf("attempts=%d, err=%v", calls.Load(), err)
			}
		})
	}
	if _, err := NewWithRetry(urlutil.Origin(urlutil.HTTP, testurl.Localhost).String(), "", DefaultTimeouts(), -1); err == nil {
		t.Fatal("accepted negative retry")
	}
}
func TestBodyReadTimeoutIsRetried(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Length", "100")
			_, _ = io.WriteString(w, `{"items":`)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	defer server.Close()
	timeouts := DefaultTimeouts()
	timeouts.Request = 100 * time.Millisecond
	for _, tc := range []struct {
		retry int
		exit  int
	}{{0, 7}, {1, 0}} {
		calls.Store(0)
		c, err := NewWithRetry(server.URL, "", timeouts, tc.retry)
		if err != nil {
			t.Fatal(err)
		}
		var result map[string]any
		err = c.do(context.Background(), http.MethodGet, foundryurl.Paths().UnversionedAPI(), nil, nil, &result)
		c.CloseIdleConnections()
		if tc.exit == 0 && err != nil || tc.exit != 0 && (err == nil || fault.From(err).Exit != tc.exit) {
			t.Fatalf("retry=%d: err=%v, want exit %d", tc.retry, err, tc.exit)
		}
	}
}

func TestRetryableV1Errors(t *testing.T) {
	for _, tc := range []struct {
		method, body string
		want         int32
	}{
		{http.MethodGet, `{"code":"UNAVAILABLE","category":"UNAVAILABLE","retryable":true}`, 3},
		{http.MethodGet, `{"code":"INTERNAL"}`, 1},
		{http.MethodPost, `{"code":"UNAVAILABLE","category":"UNAVAILABLE","retryable":true}`, 1},
	} {
		var count atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			count.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, tc.body)
		}))
		c, err := New(server.URL, "")
		if err != nil {
			t.Fatal(err)
		}
		if err = c.do(context.Background(), tc.method, foundryurl.Paths().Runs(), nil, nil, nil); err == nil || count.Load() != tc.want {
			t.Errorf("%s %s: attempts=%d: %v", tc.method, tc.body, count.Load(), err)
		}
		c.CloseIdleConnections()
		server.Close()
	}
}
func TestRedirectIsolation(t *testing.T) {
	destination := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("redirect followed") }))
	defer destination.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, destination.URL, http.StatusFound) }))
	defer redirect.Close()
	c, err := New(redirect.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	if err = c.do(context.Background(), "GET", foundryurl.Paths().UnversionedAPI(), nil, nil, nil); err == nil {
		t.Fatal("redirect accepted")
	}
}
func TestRejectCredentialURLs(t *testing.T) {
	for _, base := range []string{urlutil.Join(url.URL{Scheme: "file"}, "tmp", "file").String(), (&url.URL{Scheme: urlutil.HTTPS, Host: "example.com", User: url.UserPassword("user", "secret")}).String(), urlutil.WithQuery(urlutil.Origin(urlutil.HTTPS, testurl.ExampleHost), url.Values{testurl.QuerySecret: {"hidden"}}).String(), (&url.URL{Scheme: urlutil.HTTPS, Host: "example.com", Fragment: "fragment"}).String()} {
		_, err := New(base, "")
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("URL validation: %v", err)
		}
	}
}

func TestCancellationDuringResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":`)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	c, err := New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	var out any
	err = c.do(ctx, "GET", foundryurl.Paths().Deployments(), nil, nil, &out)
	if err == nil || fault.From(err).Exit != 7 {
		t.Fatalf("body cancellation lost caller deadline: %v", err)
	}
}
