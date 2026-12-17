package foundry

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/logging"
)

// redacted replaces every value the HTTP log must not show.
const redacted = "[REDACTED]"

// maxLoggedBody bounds the JSON bodies captured at trace level. Larger bodies
// are summarized by size, since a truncated body cannot be reliably redacted.
const maxLoggedBody = 1 << 20

// Header and query values are shown only when listed here. Everything else,
// including Authorization and storage signing headers, is redacted by default.
var (
	loggedHeaders = []string{
		"Accept", "Accept-Encoding", "Age", "Cache-Control", "Connection", "Content-Encoding",
		"Content-Length", "Content-Type", "Date", "Etag", "Retry-After", "Server", "Traceparent",
		"Transfer-Encoding", "User-Agent", "Vary", "X-Amz-Request-Id", "X-Amzn-Requestid",
		"X-Correlation-Id", "X-Request-Id",
	}
	loggedQuery = []string{"after", "kind", "limit", "name", "resourceId"}
	// requestIDHeaders identify a request to the server's operators.
	requestIDHeaders = []string{"X-Request-Id", "X-Correlation-Id", "X-Amzn-Requestid", "X-Amz-Request-Id"}
	// sensitiveFields are JSON object keys whose values are redacted when their
	// lowercase name contains one of these words.
	sensitiveFields = []string{"authorization", "cookie", "credential", "password", "private", "secret", "signature", "token", "verifier"}
)

// requestNumber correlates the lines of one request when requests interleave.
var requestNumber atomic.Uint64

// loggingTransport logs each request and response through the request
// context's logger: summaries at debug, headers and JSON bodies at trace.
type loggingTransport struct{ next *http.Transport }

// CloseIdleConnections lets http.Client.CloseIdleConnections reach the pool.
func (t loggingTransport) CloseIdleConnections() { t.next.CloseIdleConnections() }

func (t loggingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	log := logging.Component(ctx, "http")
	if !log.Enabled(ctx, slog.LevelDebug) {
		return t.next.RoundTrip(req)
	}
	log = log.With("req", requestNumber.Add(1))
	trace := log.Enabled(ctx, logging.LevelTrace)
	attrs := []any{"method", req.Method, "url", redactURL(req.URL)}
	if req.ContentLength > 0 {
		attrs = append(attrs, "bytes", req.ContentLength)
	}
	log.DebugContext(ctx, "request", attrs...)
	if trace {
		log.Log(ctx, logging.LevelTrace, "request headers", headerAttrs(req.Header)...)
		logRequestBody(ctx, log, req)
	}
	start := time.Now()
	resp, err := t.next.RoundTrip(req)
	elapsed := time.Since(start)
	if elapsed >= time.Millisecond {
		elapsed = elapsed.Round(time.Millisecond)
	} else {
		elapsed = elapsed.Round(time.Microsecond)
	}
	if err != nil {
		// Transport errors from RoundTrip are not wrapped with the URL.
		log.DebugContext(ctx, "request failed", "duration", elapsed, "error", err)
		return resp, err
	}
	attrs = []any{"status", resp.StatusCode, "duration", elapsed}
	if resp.ContentLength >= 0 {
		attrs = append(attrs, "bytes", resp.ContentLength)
	}
	for _, name := range requestIDHeaders {
		if id := resp.Header.Get(name); id != "" {
			attrs = append(attrs, "request_id", id)
			break
		}
	}
	log.DebugContext(ctx, "response", attrs...)
	if trace {
		log.Log(ctx, logging.LevelTrace, "response headers", headerAttrs(resp.Header)...)
		if isJSON(resp.Header) && resp.Body != nil {
			resp.Body = &loggedBody{ReadCloser: resp.Body, ctx: ctx, log: log}
		}
	}
	return resp, nil
}

func headerAttrs(h http.Header) []any {
	names := make([]string, 0, len(h))
	for name := range h {
		names = append(names, name)
	}
	slices.Sort(names)
	attrs := make([]any, 0, 2*len(names))
	for _, name := range names {
		value := redacted
		if slices.Contains(loggedHeaders, http.CanonicalHeaderKey(name)) {
			value = strings.Join(h[name], ", ")
		}
		attrs = append(attrs, name, value)
	}
	return attrs
}

// redactURL drops user information and every query value not known to be
// safe, which removes the credentials in signed storage URLs.
func redactURL(u *url.URL) string {
	clean := *u
	clean.User = nil
	clean.Fragment, clean.RawFragment = "", ""
	query := u.Query()
	if len(query) == 0 {
		return clean.String()
	}
	clean.RawQuery = ""
	keys := make([]string, 0, len(query))
	for key := range query {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, key := range keys {
		for _, value := range query[key] {
			if b.Len() > 0 {
				b.WriteByte('&')
			}
			b.WriteString(url.QueryEscape(key) + "=")
			if slices.Contains(loggedQuery, key) {
				b.WriteString(url.QueryEscape(value))
			} else {
				b.WriteString(redacted)
			}
		}
	}
	return clean.String() + "?" + b.String()
}

func isJSON(h http.Header) bool {
	media, _, err := mime.ParseMediaType(h.Get("Content-Type"))
	return err == nil && (media == "application/json" || strings.HasSuffix(media, "+json"))
}

// logRequestBody logs a replayable JSON request body. Uploads are streamed
// without GetBody and are never logged.
func logRequestBody(ctx context.Context, log *slog.Logger, req *http.Request) {
	if req.GetBody == nil || req.ContentLength <= 0 || !isJSON(req.Header) {
		return
	}
	body, err := req.GetBody()
	if err != nil {
		return
	}
	defer func() { _ = body.Close() }()
	data, err := io.ReadAll(io.LimitReader(body, maxLoggedBody+1))
	if err != nil {
		return
	}
	log.Log(ctx, logging.LevelTrace, "request body", bodyAttr(data))
}

// loggedBody captures what the client reads of a JSON response and logs it
// when the body is closed, leaving reads and their errors unchanged.
type loggedBody struct {
	io.ReadCloser
	ctx    context.Context
	log    *slog.Logger
	data   []byte
	total  int
	closed bool
}

func (b *loggedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.total += n
	if room := maxLoggedBody + 1 - len(b.data); room > 0 {
		b.data = append(b.data, p[:min(n, room)]...)
	}
	return n, err
}

func (b *loggedBody) Close() error {
	if !b.closed {
		b.closed = true
		b.log.Log(b.ctx, logging.LevelTrace, "response body", bodyAttr(b.data))
	}
	return b.ReadCloser.Close()
}

func bodyAttr(data []byte) slog.Attr {
	if len(data) > maxLoggedBody {
		return slog.String("body", "[not shown: over 1 MiB]")
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return slog.String("body", "")
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return slog.String("body", "[not shown: invalid JSON]")
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(redactJSON(value)) != nil {
		return slog.String("body", "[not shown: invalid JSON]")
	}
	return slog.String("body", strings.TrimSuffix(out.String(), "\n"))
}

// redactJSON replaces sensitive fields, header maps, and query values in URLs.
func redactJSON(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for key, field := range v {
			switch {
			case sensitiveField(key), strings.EqualFold(key, "env"), strings.EqualFold(key, "args"):
				v[key] = redacted
			case strings.EqualFold(key, "headers"):
				v[key] = redactHeaderMap(field)
			default:
				v[key] = redactJSON(field)
			}
		}
	case []any:
		for i := range v {
			v[i] = redactJSON(v[i])
		}
	case string:
		if u, err := url.Parse(v); err == nil && u.Host != "" && (u.RawQuery != "" || u.User != nil) {
			return redactURL(u)
		}
	}
	return value
}

func sensitiveField(key string) bool {
	key = strings.ToLower(key)
	return slices.ContainsFunc(sensitiveFields, func(word string) bool { return strings.Contains(key, word) })
}

func redactHeaderMap(value any) any {
	headers, ok := value.(map[string]any)
	if !ok {
		return redactJSON(value)
	}
	for name := range headers {
		if !slices.Contains(loggedHeaders, http.CanonicalHeaderKey(name)) {
			headers[name] = redacted
		}
	}
	return headers
}
