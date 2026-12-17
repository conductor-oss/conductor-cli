// Package foundry is the thin REST client for the Foundry API. Named operations
// own all HTTP methods, paths, query parameters, wire encoding, and storage uploads.
package foundry

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/buildinfo"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/logging"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
	"github.com/conductor-oss/conductor-cli/internal/useragent"
)

type Client struct {
	// PageSize overrides the API page size; zero uses the server default.
	PageSize   int
	endpoints  foundryurl.Endpoints
	tokens     TokenSource
	httpClient *http.Client
	timeouts   Timeouts
	retry      int
}

// TokenSource supplies the bearer token for each request and learns which
// tokens Foundry rejected. A rejected request is not replayed.
type TokenSource interface {
	Token(context.Context) (string, error)
	Invalidate(token string)
}

// StaticToken sends one fixed bearer token; empty sends no Authorization header.
type StaticToken string

func (t StaticToken) Token(context.Context) (string, error) { return string(t), nil }
func (StaticToken) Invalidate(string)                       {}

// DefaultRetry is the number of retries after a failed first attempt.
const DefaultRetry = 2

type Timeouts struct {
	Request    time.Duration
	Connect    time.Duration
	UploadIdle time.Duration
	LogIdle    time.Duration
}

func DefaultTimeouts() Timeouts {
	return Timeouts{Request: 60 * time.Second, Connect: 10 * time.Second, UploadIdle: 30 * time.Second, LogIdle: 45 * time.Second}
}

func newHTTPClient(timeouts Timeouts) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = timeouts.Request
	transport.TLSHandshakeTimeout = timeouts.Connect
	transport.DialContext = (&net.Dialer{Timeout: timeouts.Connect, KeepAlive: 30 * time.Second}).DialContext
	return &http.Client{Timeout: timeouts.Request, Transport: loggingTransport{next: transport}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func New(base, token string) (*Client, error) {
	return NewWithTimeouts(base, token, DefaultTimeouts())
}

func NewWithTimeouts(base, token string, timeouts Timeouts) (*Client, error) {
	return NewWithRetry(base, token, timeouts, DefaultRetry)
}

func NewWithRetry(base, token string, timeouts Timeouts, retry int) (*Client, error) {
	return NewWithTokenSource(base, StaticToken(token), timeouts, retry)
}

func NewWithTokenSource(base string, tokens TokenSource, timeouts Timeouts, retry int) (*Client, error) {
	endpoints, err := foundryurl.New(base)
	if err != nil {
		return nil, fault.New(2, err.Error())
	}
	if timeouts.Request <= 0 || timeouts.Connect <= 0 || timeouts.UploadIdle <= 0 {
		return nil, fault.New(2, "timeouts must be greater than zero")
	}
	if retry < 0 {
		return nil, fault.New(2, "retry must not be negative")
	}
	return &Client{endpoints: endpoints, tokens: tokens, httpClient: newHTTPClient(timeouts), timeouts: timeouts, retry: retry}, nil
}

func (c *Client) do(ctx context.Context, method string, path *url.URL, query url.Values, body, out any) error {
	var data []byte
	var err error
	if body != nil {
		data, err = json.Marshal(body)
	}
	if err != nil {
		return err
	}
	retries := 0
	if method == http.MethodGet {
		retries = c.retry
	}
	for attempt := 0; ; attempt++ {
		err = c.attempt(ctx, method, path, query, data, out)
		var f *fault.Error
		if attempt == retries || !errors.As(err, &f) || !f.Retryable || f.Status == http.StatusUnauthorized {
			return err
		}
		logging.Component(ctx, "http").WarnContext(ctx, "retrying request", "method", method, "path", path.EscapedPath(), "attempt", attempt+1, "delay", retryDelay(attempt), "error", err)
		if err = Pause(ctx, retryDelay(attempt)); err != nil {
			return err
		}
	}
}

// Endpoints returns the validated URLs configured for this client.
func (c *Client) Endpoints() foundryurl.Endpoints { return c.endpoints }

func retryDelay(attempt int) time.Duration {
	if attempt >= 6 {
		return 5 * time.Second
	}
	return time.Duration(100<<attempt) * time.Millisecond
}

func (c *Client) attempt(ctx context.Context, method string, path *url.URL, query url.Values, data []byte, out any) error {
	response, err := c.send(ctx, method, path, query, bytes.NewReader(data), "application/json")
	if err != nil {
		return c.explainError(err)
	}
	defer func() { _ = response.Body.Close() }()
	pollAfter := parseRetryAfter(response.Header.Get("Retry-After"), time.Now())
	if err := decode(ctx, response, out); err != nil {
		return c.explainError(err)
	}
	switch result := out.(type) {
	case *Accepted:
		result.PollAfter = pollAfter
	case *Run:
		result.PollAfter = pollAfter
	}
	return nil
}

func (c *Client) send(ctx context.Context, method string, path *url.URL, query url.Values, body io.Reader, contentType string) (*http.Response, error) {
	token, err := c.tokens.Token(ctx)
	if err != nil {
		return nil, err
	}
	if strings.ContainsAny(token, "\r\n") {
		return nil, fault.New(2, "invalid token header")
	}
	endpoint, err := urlutil.AppendRoute(*c.endpoints.Root(), path)
	if err != nil {
		return nil, err
	}
	endpoint = urlutil.WithQuery(endpoint, query)

	req, err := http.NewRequestWithContext(ctx, method, endpoint.String(), body)
	if err != nil {
		return nil, fault.New(1, "could not construct request")
	}
	req.Header.Set("Content-Type", contentType)
	if contentType == logContentType {
		req.Header.Set("Accept", logContentType)
	}
	if section, ok := body.(*io.SectionReader); ok {
		req.ContentLength = section.Size()
	}
	metadata := buildinfo.Current()
	req.Header.Set("User-Agent", useragent.Format(metadata.Version, metadata.Commit))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	r, err := c.httpClient.Do(req)
	if err == nil && r.StatusCode == http.StatusUnauthorized {
		c.tokens.Invalidate(token)
	}
	c.authenticated(ctx, r, err)
	return r, transportError(ctx, err)
}

// transportError deliberately omits URLs, which can contain signed credentials.
func transportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		code, message := 1, "HTTP transport failed"
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() {
			code, message = 7, "HTTP request timed out"
		}
		f := fault.New(code, message)
		f.Retryable = true
		return f
	}
	return nil
}

// decode classifies body read failures, including http.Client.Timeout firing
// mid-body, as transport errors so they are retried like failures in do.
func decode(ctx context.Context, response *http.Response, out any) error {
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return httpError(response)
	}
	body := &responseReader{Reader: response.Body}
	var err error
	if out == nil {
		_, err = io.Copy(io.Discard, body)
	} else {
		err = json.NewDecoder(body).Decode(out)
	}
	if body.readErr != nil {
		return transportError(ctx, body.readErr)
	}
	var read net.Error
	if ctx.Err() != nil || errors.As(err, &read) {
		return transportError(ctx, err)
	}
	if err != nil {
		return fault.New(1, "invalid Foundry response")
	}
	return nil
}

// A truncated HTTP body and incomplete JSON can both yield io.ErrUnexpectedEOF.
// Record reader failures separately so only transport failures are retryable.
type responseReader struct {
	io.Reader
	readErr error
}

func (r *responseReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		r.readErr = err
	}
	return n, err
}

func httpError(r *http.Response) error {
	var p struct {
		Detail, Title, Code, TraceID, Message, CorrelationID, Category string
		Retryable                                                      bool
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&p)
	code := map[int]int{http.StatusBadRequest: 2, http.StatusUnauthorized: 5, http.StatusForbidden: 5, http.StatusNotFound: 3, http.StatusConflict: 4}[r.StatusCode]
	if code == 0 {
		code = 1
	}
	// v1 reports some conflicts and capability failures as 400; newer problem
	// responses can also identify unsupported requests by code alone.
	switch {
	case p.Code == "NOT_IMPLEMENTED" || p.Code == "UNSUPPORTED" || r.StatusCode == http.StatusNotImplemented || p.Category == "CAPABILITY":
		code = 6
	case r.StatusCode == http.StatusBadRequest && p.Category == "CONFLICT":
		code = 4
	}
	message := cmp.Or(p.Message, p.Detail, p.Title, http.StatusText(r.StatusCode))
	e := fault.New(code, fmt.Sprintf("HTTP %d: %s", r.StatusCode, message))
	e.Status = r.StatusCode
	e.Code = p.Code
	e.TraceID = cmp.Or(p.CorrelationID, p.TraceID)
	e.Category = p.Category
	e.Retryable = p.Retryable || (r.StatusCode >= http.StatusBadGateway && r.StatusCode <= http.StatusGatewayTimeout)
	return e
}

func Pause(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// CloseIdleConnections releases pooled connections after a client is no longer needed.
func (c *Client) CloseIdleConnections() { c.httpClient.CloseIdleConnections() }

// Add recovery guidance without changing the server message or problem metadata.
// Signed-storage errors bypass this path and retain their separate upload handling.
func (c *Client) explainError(err error) error {
	var original *fault.Error
	if !errors.As(err, &original) || original.Hint != "" {
		return err
	}
	f := *original
	switch f.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		if advisor, ok := c.tokens.(interface{ AuthenticationHint(int) string }); ok {
			f.Hint = advisor.AuthenticationHint(f.Status)
		} else {
			f.Hint = "Check your credentials and workspace access. Run conductor deployments identity show and see conductor deployments login --help."
		}
	default:
		if f.Message == "HTTP transport failed" || f.Message == "HTTP request timed out" {
			f.Hint = "Check --foundry-url or FOUNDRY_URL and your network connection; confirm the Foundry server is reachable. See conductor deployments login --help for setup."
		}
	}
	return &f
}

func (c *Client) authenticated(ctx context.Context, r *http.Response, err error) {
	if err == nil && r.StatusCode >= 200 && r.StatusCode < 300 {
		if observer, ok := c.tokens.(interface{ Authenticated(context.Context) }); ok {
			observer.Authenticated(ctx)
		}
	}
}

// WithToken returns a client that shares the transport and uses a fixed credential.
func (c *Client) WithToken(token string) *Client {
	result := *c
	result.tokens = StaticToken(token)
	return &result
}
