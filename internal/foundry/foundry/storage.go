package foundry

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/logging"
)

// UploadSigned uploads a section to storage using only the signed URL's headers.
// sent receives the cumulative bytes read for the current attempt and may be nil.
func UploadSigned(ctx context.Context, source io.ReaderAt, offset, size int64, signed SignedURL, fetch func(context.Context) (SignedURL, error), sent func(int64)) (string, error) {
	return uploadSigned(ctx, source, offset, size, signed, fetch, sent, DefaultTimeouts(), DefaultRetry)
}

func (c *Client) UploadSigned(ctx context.Context, source io.ReaderAt, offset, size int64, signed SignedURL, fetch func(context.Context) (SignedURL, error), sent func(int64)) (string, error) {
	return uploadSigned(ctx, source, offset, size, signed, fetch, sent, c.timeouts, c.retry)
}

func uploadSigned(ctx context.Context, source io.ReaderAt, offset, size int64, signed SignedURL, fetch func(context.Context) (SignedURL, error), sent func(int64), timeouts Timeouts, retry int) (string, error) {
	// One client per upload keeps connections pooled across retries; idle
	// inactivity, not an overall timeout, bounds the request.
	client := newHTTPClient(timeouts)
	client.Timeout = 0
	defer client.CloseIdleConnections()
	for refresh := 0; ; refresh++ {
		if refresh > 0 || !signed.ExpiresAt.After(time.Now()) {
			var err error
			if signed, err = fetch(ctx); err != nil {
				return "", err
			}
		}
		if !signed.ExpiresAt.After(time.Now()) {
			return "", fault.New(1, "Foundry returned an expired upload URL")
		}
		etag, stale, err := putWithRetry(ctx, client, source, offset, size, signed, sent, timeouts, retry)
		if !stale || refresh > 0 {
			return etag, err
		}
		logging.Component(ctx, "upload").InfoContext(ctx, "signed upload URL rejected or expired; requesting a new one")
	}
}

// putWithRetry reports stale when storage rejects the signed URL with HTTP 403
// or the URL expires before a retry, so the caller can fetch a fresh one.
func putWithRetry(ctx context.Context, client *http.Client, source io.ReaderAt, offset, size int64, signed SignedURL, sent func(int64), timeouts Timeouts, retry int) (string, bool, error) {
	for attempt := 0; ; attempt++ {
		etag, status, err := put(ctx, client, signed, io.NewSectionReader(source, offset, size), size, sent, timeouts)
		if status == http.StatusForbidden {
			return "", true, err
		}
		if err == nil || attempt == retry || !fault.From(err).Retryable {
			return etag, false, err
		}
		logging.Component(ctx, "upload").WarnContext(ctx, "retrying signed upload", "attempt", attempt+1, "delay", retryDelay(attempt), "error", err)
		if perr := Pause(ctx, retryDelay(attempt)); perr != nil {
			return "", false, perr
		}
		if !signed.ExpiresAt.After(time.Now()) {
			return "", true, err
		}
	}
}

type activityReader struct {
	reader io.Reader
	last   *atomic.Int64
	total  int64
	sent   func(int64)
}

func (r *activityReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if n > 0 {
		r.last.Store(time.Now().UnixNano())
		r.total += int64(n)
		if r.sent != nil {
			r.sent(r.total)
		}
	}
	return n, err
}
func watchIdle(ctx context.Context, cancel context.CancelCauseFunc, last *atomic.Int64, timeout time.Duration) {
	timer := time.NewTicker(min(time.Second, max(time.Millisecond, timeout/4)))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if time.Since(time.Unix(0, last.Load())) >= timeout {
				cancel(context.DeadlineExceeded)
				return
			}
		}
	}
}
func put(ctx context.Context, client *http.Client, signed SignedURL, body io.Reader, size int64, sent func(int64), timeouts Timeouts) (string, int, error) {
	parent := ctx
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	go watchIdle(ctx, cancel, &last, timeouts.UploadIdle)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, signed.UploadURL, &activityReader{reader: body, last: &last, sent: sent})
	if err != nil {
		return "", 0, fault.New(1, "invalid storage upload URL")
	}
	req.ContentLength = size
	for k, v := range signed.UploadHeaders {
		req.Header.Set(k, v)
	}
	r, err := client.Do(req)
	if err != nil {
		if parent.Err() == nil && errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
			f := fault.New(7, "signed upload timed out due to inactivity")
			f.Retryable = true
			return "", 0, f
		}
		return "", 0, transportError(parent, err)
	}
	defer func() { _ = r.Body.Close() }()
	if r.StatusCode < 200 || r.StatusCode >= 300 {
		f := fault.New(1, fmt.Sprintf("upload failed with HTTP %d", r.StatusCode))
		f.Retryable = r.StatusCode >= http.StatusBadGateway && r.StatusCode <= http.StatusGatewayTimeout
		return "", r.StatusCode, f
	}
	return r.Header.Get("ETag"), r.StatusCode, nil
}
