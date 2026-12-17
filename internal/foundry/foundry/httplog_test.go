package foundry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/logging"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func traceContext(level slog.Level) (context.Context, *bytes.Buffer) {
	var out bytes.Buffer
	return logging.NewContext(context.Background(), logging.New(&out, logging.Options{Level: level})), &out
}

func requireRedacted(t *testing.T, log string, secrets ...string) {
	t.Helper()
	for _, secret := range secrets {
		if strings.Contains(log, secret) {
			t.Fatalf("log contains %q:\n%s", secret, log)
		}
	}
}

func TestHTTPLogRedactsCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Request-Id", "req-123")
		w.Header().Set("Set-Cookie", "session=cookie-secret")
		switch r.URL.Path {
		case foundryurl.Paths().CLIToken("pending").EscapedPath():
			_, _ = io.WriteString(w, `{"token":"issued-token"}`)
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"uploadUrl":   urlutil.WithQuery(testurl.New(*testurl.StorageOrigin()).Archive(), url.Values{testurl.QueryAWSSignature: {"url-signature"}, testurl.QueryAWSCredential: {"url-credential"}}).String(),
				"headers":     map[string]string{"Content-Type": "application/zip", "x-goog-signature": "header-signature"},
				"uploadToken": "upload-token-secret",
				"items":       []map[string]string{{"name": "demo", "apiKeySecret": "nested-secret"}},
			})
		}
	}))
	defer server.Close()
	ctx, out := traceContext(logging.LevelTrace)
	exchange, err := New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	defer exchange.CloseIdleConnections()
	var issued struct {
		Token string `json:"token"`
	}
	if err = exchange.do(ctx, http.MethodPost, foundryurl.Paths().CLIToken("pending"), nil, map[string]string{"verifier": "handoff-proof-value"}, &issued); err != nil || issued.Token != "issued-token" {
		t.Fatalf("exchange: %v", err)
	}
	client, err := New(server.URL, "bearer-secret")
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err = client.do(ctx, http.MethodGet, foundryurl.Paths().Artifacts(), url.Values{foundryurl.QueryName: {"demo"}, testurl.QuerySignature: {"query-secret"}}, nil, &body); err != nil {
		t.Fatal(err)
	}
	if err = client.do(ctx, http.MethodPost, foundryurl.Paths().CLIToken("test"), nil, map[string]string{"verifier": "cli-proof-secret"}, &body); err != nil {
		t.Fatal(err)
	}
	log := out.String()
	requireRedacted(t, log, "handoff-proof-value", "issued-token", "bearer-secret", "query-secret", "cookie-secret",
		"url-signature", "url-credential", "header-signature", "upload-token-secret", "nested-secret", "cli-proof-secret")
	for _, want := range []string{
		`[DEBUG] http: request req=`, fmt.Sprintf(`method=GET url="%s?%s=demo&%s=[REDACTED]"`, testutil.Foundry(t, server.URL).Artifacts(), foundryurl.QueryName, testurl.QuerySignature),
		`status=200`, `request_id=req-123`,
		`Authorization=[REDACTED]`, `Set-Cookie=[REDACTED]`, `Content-Type=application/json`,
		`body="{\"verifier\":\"[REDACTED]\"}"`,
		`body="{\"token\":\"[REDACTED]\"}"`,
		fmt.Sprintf(`%s?%s=[REDACTED]&%s=[REDACTED]`, testurl.New(*testurl.StorageOrigin()).Archive(), testurl.QueryAWSCredential, testurl.QueryAWSSignature),
		`\"Content-Type\":\"application/zip\"`, `\"x-goog-signature\":\"[REDACTED]\"`, `\"name\":\"demo\"`,
	} {
		if !strings.Contains(log, want) {
			t.Fatalf("log lacks %q:\n%s", want, log)
		}
	}
}

func TestHTTPLogLevels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[]}`)
	}))
	defer server.Close()
	client, err := New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		level         slog.Level
		debug, bodies bool
	}{{slog.LevelInfo, false, false}, {slog.LevelDebug, true, false}, {logging.LevelTrace, true, true}} {
		ctx, out := traceContext(tc.level)
		if err = client.do(ctx, http.MethodGet, foundryurl.Paths().Deployments(), nil, nil, nil); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(out.String(), "http: response"); got != tc.debug {
			t.Fatalf("level %v: response logged=%t:\n%s", tc.level, got, out.String())
		}
		if got := strings.Contains(out.String(), `body="{\"items\":[]}"`); got != tc.bodies {
			t.Fatalf("level %v: body logged=%t:\n%s", tc.level, got, out.String())
		}
	}
}

func TestSignedUploadLogOmitsSignatures(t *testing.T) {
	var puts int
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if puts++; puts == 1 {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, "<Error><SignatureProvided>xml-signature</SignatureProvided></Error>")
			return
		}
		w.Header().Set("ETag", `"etag"`)
	}))
	defer storage.Close()
	ctx, out := traceContext(logging.LevelTrace)
	signed := SignedURL{
		UploadURL:     urlutil.WithQuery(testurl.New(*testutil.URL(t, storage.URL)).Archive(), url.Values{testurl.QueryGCSSignature: {"url-signature"}}).String(),
		UploadHeaders: map[string]string{"X-Goog-Signature": "header-signature", "Content-Type": "application/zip"},
		ExpiresAt:     time.Now().Add(time.Hour),
	}
	if _, err := UploadSigned(ctx, strings.NewReader("payload"), 0, 7, signed, nil, nil); err != nil {
		t.Fatal(err)
	}
	log := out.String()
	requireRedacted(t, log, "url-signature", "header-signature", "xml-signature", "payload")
	for _, want := range []string{fmt.Sprintf(`%s?%s=[REDACTED]"`, testurl.Paths().Archive(), testurl.QueryGCSSignature), `bytes=7`, `status=502`, `[WARN]  upload: retrying signed upload attempt=1`, `Etag="\"etag\""`} {
		if !strings.Contains(log, want) {
			t.Fatalf("log lacks %q:\n%s", want, log)
		}
	}
}

func TestRuntimeTraceRedaction(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"runId":"run","runtimeConfiguration":{"requested":{"args":["private-argument"],"env":{"PRIVATE_NAME":"private-value"}},"applicationState":"APPLIED"}}`)
	}))
	defer server.Close()
	client, err := New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	ctx, log := traceContext(logging.LevelTrace)
	args := []string{"private-argument"}
	env := map[string]string{"PRIVATE_NAME": "private-value"}
	if _, err = client.ConfigureDeployment(ctx, "id", RuntimeConfigurationChange{Args: &args, Env: &env}); err != nil {
		t.Fatal(err)
	}
	if _, err = client.GetRun(ctx, "run"); err != nil {
		t.Fatal(err)
	}
	requireRedacted(t, log.String(), "private-argument", "PRIVATE_NAME", "private-value")
	if !strings.Contains(log.String(), "APPLIED") {
		t.Fatalf("missing runtime status in trace: %s", log.String())
	}
}
