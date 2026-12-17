package foundry

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

const logContentType = "application/x-ndjson"
const maxLogRecordBytes = 2 << 20

var errLogIdle = errors.New("log stream timed out waiting for a record or heartbeat")

type LogOptions struct {
	Follow bool
	Tail   string
	Since  string
}

func (o LogOptions) Validate() error {
	if o.Tail != "all" {
		if o.Tail == "" || strings.Trim(o.Tail, "0123456789") != "" {
			return fault.New(2, "--tail must be all or a nonnegative integer")
		}
		if _, err := strconv.ParseInt(o.Tail, 10, 64); err != nil {
			return fault.New(2, "--tail exceeds the supported integer range")
		}
	}
	if o.Since != "" {
		if _, err := time.Parse(time.RFC3339Nano, o.Since); err == nil {
			return nil
		}
		if !validLogDuration(o.Since) {
			return fault.New(2, "--since must be a nonnegative duration or an RFC 3339 time")
		}
	}
	return nil
}

var logDurationPart = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)(ns|us|µs|μs|ms|s|m|h)`)

func validLogDuration(value string) bool {
	if value == "0" {
		return true
	}
	consumed := 0
	nanos := new(big.Rat)
	for _, part := range logDurationPart.FindAllStringSubmatchIndex(value, -1) {
		if part[0] != consumed {
			return false
		}
		amount, ok := new(big.Rat).SetString(value[part[2]:part[3]])
		if !ok {
			return false
		}
		unit, err := time.ParseDuration("1" + value[part[4]:part[5]])
		if err != nil {
			return false
		}
		nanos.Add(nanos, amount.Mul(amount, new(big.Rat).SetInt64(int64(unit))))
		consumed = part[1]
	}
	return consumed > 0 && consumed == len(value) && nanos.IsInt() && nanos.Num().IsInt64()
}

type LogSource struct {
	ID string `json:"id"`
}

// LogRecord preserves the server's timestamps, including fractional precision.
type LogRecord struct {
	Type       string    `json:"type"`
	Timestamp  string    `json:"timestamp"`
	ObservedAt string    `json:"observedAt,omitempty"`
	Message    string    `json:"message"`
	Source     LogSource `json:"source"`
}

type LogWarning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// StreamDeploymentLogs calls sinks synchronously, in received order, without replay.
// A sink must return promptly or observe ctx if it performs blocking work.
func (c *Client) StreamDeploymentLogs(ctx context.Context, id string, options LogOptions, record func(LogRecord) error, warning func(LogWarning) error) error {
	if err := options.Validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stream := *c
	client := *c.httpClient
	client.Timeout = 0
	stream.httpClient = &client
	response, err := stream.openLogs(ctx, id, options)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	idle := c.timeouts.LogIdle
	if idle <= 0 {
		idle = 45 * time.Second
	}
	err = readLogsWithIdle(ctx, response.Body, options.Follow, record, warning, idle, func() { cancel(errLogIdle) })
	if errors.Is(context.Cause(ctx), errLogIdle) {
		return fault.New(7, errLogIdle.Error())
	}
	return err
}

func (c *Client) openLogs(ctx context.Context, id string, options LogOptions) (*http.Response, error) {
	query := url.Values{foundryurl.QueryFollow: {strconv.FormatBool(options.Follow)}, foundryurl.QueryTail: {options.Tail}}
	if options.Since != "" {
		query.Set(foundryurl.QuerySince, options.Since)
	}
	for attempt := 0; ; attempt++ {
		response, err := c.openLogAttempt(ctx, foundryurl.Paths().DeploymentLogs(id), query)
		var f *fault.Error
		if err == nil || attempt == c.retry || !errors.As(err, &f) || !f.Retryable || f.Status == http.StatusUnauthorized {
			return response, c.explainError(err)
		}
		if err := Pause(ctx, retryDelay(attempt)); err != nil {
			return nil, err
		}
	}
}

func (c *Client) openLogAttempt(ctx context.Context, path *url.URL, query url.Values) (*http.Response, error) {
	response, err := c.send(ctx, http.MethodGet, path, query, nil, logContentType)
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		defer func() { _ = response.Body.Close() }()
		timer := time.AfterFunc(c.timeouts.Request, func() { _ = response.Body.Close() })
		defer timer.Stop()
		return nil, logHTTPError(response)
	}
	media, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || media != logContentType {
		_ = response.Body.Close()
		return nil, fault.New(1, "invalid log response content type")
	}
	return response, nil
}

func logHTTPError(response *http.Response) error {
	err := httpError(response)
	var f *fault.Error
	if errors.As(err, &f) && (f.Code == "LOG_CREDENTIALS_EXPIRED" || f.Code == "LOG_RESOURCE_NOT_FOUND" || f.Code == "LOG_LIMIT_EXCEEDED") {
		mapped := logFailure(f.Code, f.Message)
		mapped.Status, mapped.TraceID = f.Status, f.TraceID
		return mapped
	}
	return err
}

func readLogs(ctx context.Context, body io.Reader, follow bool, record func(LogRecord) error, warning func(LogWarning) error) error {
	return readLogsWithIdle(ctx, body, follow, record, warning, 0, nil)
}

func readLogsWithIdle(ctx context.Context, body io.Reader, follow bool, record func(LogRecord) error, warning func(LogWarning) error, idle time.Duration, expire func()) error {
	var timer *time.Timer
	if idle > 0 {
		timer = time.AfterFunc(idle, expire)
		timer.Stop()
		defer timer.Stop()
	}
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 16<<10), maxLogRecordBytes+1)
	for {
		if timer != nil {
			timer.Reset(idle)
		}
		scanned := scanner.Scan()
		if timer != nil {
			timer.Stop()
		}
		if !scanned {
			break
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := scanner.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		end, err := dispatchLog(line, record, warning)
		if err != nil {
			return err
		}
		if end {
			if follow {
				return fault.New(1, "unexpected end of log follow")
			}
			return nil
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if scanner.Err() != nil {
		return fault.New(1, "could not read log stream (record exceeds 2 MiB or connection failed)")
	}
	return fault.New(1, "log stream closed before completion")
}

func dispatchLog(line []byte, record func(LogRecord) error, warning func(LogWarning) error) (bool, error) {
	var control struct {
		Type, Code string
		Message    *string
	}
	if json.Unmarshal(line, &control) != nil {
		return false, fault.New(1, "invalid JSON in log stream")
	}
	message := ""
	if control.Message != nil {
		message = *control.Message
	}
	switch control.Type {
	case "log":
		var item LogRecord
		if control.Message == nil || json.Unmarshal(line, &item) != nil || !validLogRecord(item) {
			return false, fault.New(1, "invalid log record")
		}
		return false, record(item)
	case "warning":
		return false, warning(LogWarning{Code: control.Code, Message: message})
	case "error":
		return false, logFailure(control.Code, message)
	case "end":
		return true, nil
	default:
		return false, fault.New(1, "unknown log stream record type")
	}
}

func validLogRecord(item LogRecord) bool {
	if item.Source.ID == "" {
		return false
	}
	if _, err := time.Parse(time.RFC3339Nano, item.Timestamp); err != nil {
		return false
	}
	if item.ObservedAt != "" {
		if _, err := time.Parse(time.RFC3339Nano, item.ObservedAt); err != nil {
			return false
		}
	}
	return true
}

func logFailure(code, message string) *fault.Error {
	exit := 1
	hint := ""
	switch code {
	case "LOG_CREDENTIALS_EXPIRED":
		exit, message, hint = 5, "log stream credentials expired", "The log stream ended when its credentials expired. Run the command again."
	case "LOG_RESOURCE_NOT_FOUND":
		exit = 3
	case "LOG_LIMIT_EXCEEDED":
		exit, hint = 2, "Request less history with --tail or --since."
	}
	if message == "" {
		message = "log streaming failed"
	}
	f := fault.New(exit, message)
	f.Code, f.Hint = code, hint
	return f
}
