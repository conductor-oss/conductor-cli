//go:build integration

package integration

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type eofProbeTransport struct {
	next    http.RoundTripper
	release <-chan struct{}
	result  chan<- error
}

func (p eofProbeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Body = &eofProbeBody{ReadCloser: r.Body, remaining: r.ContentLength, release: p.release, result: p.result}
	return p.next.RoundTrip(r)
}

type eofProbeBody struct {
	io.ReadCloser
	remaining int64
	release   <-chan struct{}
	result    chan<- error
}

func (b *eofProbeBody) Read(p []byte) (int, error) {
	if b.remaining == 0 {
		// Hold the transport's final EOF check until the response has started.
		<-b.release
		n, err := b.ReadCloser.Read(p)
		b.result <- err
		return n, err
	}
	n, err := b.ReadCloser.Read(p)
	b.remaining -= int64(n)
	return n, err
}

func TestRecorderForwardsResponseWhileRequestWriterFinishes(t *testing.T) {
	release := make(chan struct{})
	result := make(chan error, 1)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Errorf("read backend request: %v", err)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, "first")
		w.(http.Flusher).Flush()
		select {
		case err := <-result:
			if !errors.Is(err, io.EOF) {
				t.Errorf("request EOF read: %v", err)
				<-r.Context().Done()
				return
			}
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, " last")
	}))
	defer backend.Close()
	tr := http.DefaultTransport.(*http.Transport).Clone()
	// Send the payload before the transport performs its final EOF check.
	tr.WriteBufferSize = 1
	defer tr.CloseIdleConnections()
	routes := recordRequestsWithTransport(t, backend.URL, eofProbeTransport{tr, release, result})
	client := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, routes.url, strings.NewReader(`{"replicas":2}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := client.Do(req)
	if err != nil {
		close(release)
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	first := make([]byte, 5)
	_, err = io.ReadFull(response.Body, first)
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	rest, err := io.ReadAll(response.Body)
	if err != nil || string(first)+string(rest) != "first last" {
		t.Fatalf("response: %q %q: %v", first, rest, err)
	}
	requests := routes.snapshot()
	if response.StatusCode != http.StatusAccepted || len(requests) != 1 || requests[0].status != http.StatusAccepted {
		t.Fatalf("status=%d, recorded requests=%+v", response.StatusCode, requests)
	}
}
