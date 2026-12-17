package foundry

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func TestSignedUploadRefreshAndIsolation(t *testing.T) {
	var puts atomic.Int32
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("Foundry token reached storage")
		}
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != "payload" || r.ContentLength != 7 {
			t.Error("upload bytes/length changed")
		}
		if puts.Add(1) == 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer storage.Close()
	signed := SignedURL{UploadURL: urlutil.WithQuery(testutil.URL(t, storage.URL), url.Values{testurl.QuerySignature: {"secret"}}).String(), ExpiresAt: time.Now().Add(time.Hour)}
	refreshes := 0
	fetch := func(context.Context) (SignedURL, error) { refreshes++; return signed, nil }
	_, err := UploadSigned(context.Background(), strings.NewReader("payload"), 0, 7, signed, fetch, nil)
	if err != nil || puts.Load() != 2 || refreshes != 1 {
		t.Fatalf("retry: %d %d %v", puts.Load(), refreshes, err)
	}
}

func TestSignedUploadRetriesTransientFailure(t *testing.T) {
	var puts atomic.Int32
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != "payload" {
			t.Errorf("upload body = %q", body)
		}
		if puts.Add(1) < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("ETag", "uploaded")
	}))
	defer storage.Close()
	c, err := NewWithRetry(urlutil.Origin(urlutil.HTTP, testurl.Localhost).String(), "", DefaultTimeouts(), 2)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	signed := SignedURL{UploadURL: storage.URL, ExpiresAt: time.Now().Add(time.Hour)}
	etag, err := c.UploadSigned(context.Background(), strings.NewReader("payload"), 0, 7, signed, nil, nil)
	if err != nil || etag != "uploaded" || puts.Load() != 3 {
		t.Fatalf("attempts=%d, etag=%q, err=%v", puts.Load(), etag, err)
	}
}

func TestSignedUploadAttemptLimitAndPermanentFailure(t *testing.T) {
	for _, tc := range []struct {
		status, retry, want int
	}{
		{http.StatusBadGateway, 0, 1},
		{http.StatusBadRequest, 2, 1},
	} {
		var puts atomic.Int32
		storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			puts.Add(1)
			w.WriteHeader(tc.status)
		}))
		c, err := NewWithRetry(urlutil.Origin(urlutil.HTTP, testurl.Localhost).String(), "", DefaultTimeouts(), tc.retry)
		if err != nil {
			t.Fatal(err)
		}
		signed := SignedURL{UploadURL: storage.URL, ExpiresAt: time.Now().Add(time.Hour)}
		_, err = c.UploadSigned(context.Background(), strings.NewReader("payload"), 0, 7, signed, nil, nil)
		c.CloseIdleConnections()
		storage.Close()
		if err == nil || int(puts.Load()) != tc.want {
			t.Errorf("status=%d, retry=%d: attempts=%d, err=%v", tc.status, tc.retry, puts.Load(), err)
		}
	}
}
func TestSignedUploadRefreshesURLThatExpiresBeforeRetry(t *testing.T) {
	var puts, refreshes atomic.Int32
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		puts.Add(1)
		if r.URL.Path == testurl.Paths().StaleUpload().Path {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("ETag", "uploaded")
	}))
	defer storage.Close()
	c, err := NewWithRetry(urlutil.Origin(urlutil.HTTP, testurl.Localhost).String(), "", DefaultTimeouts(), 2)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	signed := SignedURL{UploadURL: testurl.New(*testutil.URL(t, storage.URL)).StaleUpload().String(), ExpiresAt: time.Now().Add(50 * time.Millisecond)}
	fetch := func(context.Context) (SignedURL, error) {
		refreshes.Add(1)
		return SignedURL{UploadURL: testurl.New(*testutil.URL(t, storage.URL)).FreshUpload().String(), ExpiresAt: time.Now().Add(time.Hour)}, nil
	}
	etag, err := c.UploadSigned(context.Background(), strings.NewReader("payload"), 0, 7, signed, fetch, nil)
	if err != nil || etag != "uploaded" || puts.Load() != 2 || refreshes.Load() != 1 {
		t.Fatalf("puts=%d, refreshes=%d, etag=%q, err=%v", puts.Load(), refreshes.Load(), etag, err)
	}
}

func TestExpiredUploadURL(t *testing.T) {
	signed := SignedURL{UploadURL: "secret", ExpiresAt: time.Now().Add(-time.Hour)}
	_, err := UploadSigned(context.Background(), strings.NewReader("payload"), 0, 7, signed, func(context.Context) (SignedURL, error) { return signed, nil }, nil)
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("expired URL: %v", err)
	}
}

func TestConfiguredUploadIdleTimeout(t *testing.T) {
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer storage.Close()
	timeouts := DefaultTimeouts()
	timeouts.UploadIdle = 25 * time.Millisecond
	client, err := NewWithTimeouts(urlutil.Origin(urlutil.HTTP, testurl.Localhost).String(), "", timeouts)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	signed := SignedURL{UploadURL: storage.URL, ExpiresAt: time.Now().Add(time.Hour)}
	_, err = client.UploadSigned(context.Background(), strings.NewReader("payload"), 0, 7, signed, nil, nil)
	if err == nil {
		t.Fatal("upload exceeded the configured inactivity timeout")
	}
}
