package conductoroauthderiv

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/logging"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func TestHumanLoginBindsVerifierAndUsesAuthenticatedIdentity(t *testing.T) {
	id := strings.Repeat("a", 43)
	challenge := ""
	var server *httptest.Server
	server = httptest.NewServer(humanLoginHandler(t, &server, id, &challenge))
	defer server.Close()
	shown := false
	token, subject, err := HumanLogin(context.Background(), server.URL, foundry.DefaultTimeouts(), func(link, code string) error {
		shown = true
		if code != id[:8] || link != testutil.Foundry(t, server.URL).LoginApproval(id).String() {
			t.Fatal("incorrect approval destination")
		}
		return nil
	})
	if err != nil || !shown || token != "test-token" || subject != "user@example.com" {
		t.Fatalf("login failed: %v", err)
	}
}

func TestHumanLoginRejectsForeignApprovalDestination(t *testing.T) {
	id := strings.Repeat("a", 43)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "verificationUrl": testutil.Foundry(t, urlutil.Origin(urlutil.HTTPS, testurl.OtherHost).String()).LoginApproval(id).String()})
	}))
	defer server.Close()
	_, _, err := HumanLogin(context.Background(), server.URL, foundry.DefaultTimeouts(), func(string, string) error { t.Fatal("must not show foreign URL"); return nil })
	if err == nil {
		t.Fatal("foreign destination accepted")
	}
}

func humanLoginHandler(t *testing.T, server **httptest.Server, id string, challenge *string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case foundryurl.Paths().CLILogin().EscapedPath():
			assertLoginRequest(t, r)
			var request map[string]string
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}
			*challenge = request["challenge"]
			if len(request) != 1 || *challenge == "" {
				t.Error("incorrect challenge request")
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "verificationUrl": testutil.Foundry(t, (*server).URL).LoginApproval(id).String()})
		case foundryurl.Paths().CLIToken(id).EscapedPath():
			assertLoginRequest(t, r)
			var request map[string]string
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}
			hash := sha256.Sum256([]byte(request["verifier"]))
			if len(request) != 1 || base64.RawURLEncoding.EncodeToString(hash[:]) != *challenge {
				t.Error("verifier does not match challenge")
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"token": "test-token"})
		case foundryurl.Paths().CurrentUser().EscapedPath():
			if r.Header.Get("Authorization") != "Bearer test-token" {
				t.Error("missing token")
			}
			_, _ = w.Write([]byte(`{"id":"user@example.com","kind":"USER","tenantId":"0001"}`))
		default:
			t.Error("unexpected route")
			w.WriteHeader(http.StatusNotFound)
		}

	}
}

func assertLoginRequest(t *testing.T, r *http.Request) {
	t.Helper()
	if r.Method != http.MethodPost || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" {
		t.Error("login must use an unauthenticated POST without query parameters")
	}
}

func TestHumanLoginRejectsInvalidEndpointAsUsageError(t *testing.T) {
	_, _, err := HumanLogin(t.Context(), "://invalid", foundry.DefaultTimeouts(), func(string, string) error {
		t.Fatal("invalid endpoint displayed an approval URL")
		return nil
	})
	if err == nil || fault.From(err).Exit != 2 {
		t.Fatalf("invalid endpoint: %v", err)
	}
}

func TestHumanLoginWaitsForBrowserApproval(t *testing.T) {
	id := strings.Repeat("b", 43)
	challenge := ""
	var server *httptest.Server
	var polls atomic.Int32
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == foundryurl.Paths().CLIToken(id).EscapedPath() && polls.Add(1) == 1 {
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"token":null}`))
			return
		}
		humanLoginHandler(t, &server, id, &challenge)(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	token, user, err := HumanLogin(ctx, server.URL, foundry.DefaultTimeouts(), func(string, string) error { return nil })
	if err != nil || token != "test-token" || user != "user@example.com" || polls.Load() != 2 {
		t.Fatalf("pending login did not resume: %v", err)
	}
}

func TestHumanLoginCancellationStopsPolling(t *testing.T) {
	id := strings.Repeat("c", 43)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != foundryurl.Paths().CLILogin().EscapedPath() {
			t.Error("cancelled login continued polling")
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "verificationUrl": testutil.Foundry(t, server.URL).LoginApproval(id).String()})
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, _, err := HumanLogin(ctx, server.URL, foundry.DefaultTimeouts(), func(string, string) error { cancel(); return nil })
	if err == nil {
		t.Fatal("cancelled login succeeded")
	}
}

func TestApprovalURLValidation(t *testing.T) {
	id := strings.Repeat("a", 43)
	endpoint := testutil.Foundry(t, testurl.New(*foundryurl.Example()).Proxy().String()).UnversionedAPI().String()
	link := testutil.Foundry(t, endpoint).LoginApproval(id).String()
	if !validApproval(testutil.Foundry(t, endpoint), link, id) {
		t.Fatal("canonical approval URL rejected")
	}
	for _, destination := range []string{
		link + "&redirect_uri=https://other.example", link + "&cli=" + id,
		link + "&cli=another", link + "#", link + "#fragment", link + ";extra=x",
		strings.Replace(link, "https:", "http:", 1),
		strings.Replace(link, "foundry.example.com", "other.example", 1),
		strings.Replace(link, "foundry.example.com", "foundry.example.com:443", 1),
		strings.Replace(link, "foundry.example.com", "user@foundry.example.com", 1),
		strings.Replace(link, "/users/login", "/users/%6cogin", 1),
		strings.Replace(link, "/users/login", "/other", 1),
		"javascript:alert(1)", "file:///tmp/login", link + "\n",
	} {
		if validApproval(testutil.Foundry(t, endpoint), destination, id) {
			t.Errorf("accepted %q", destination)
		}
	}
	for _, invalidID := range []string{"", "short", strings.Repeat("a", 42) + "/"} {
		if validApproval(testutil.Foundry(t, endpoint), testutil.Foundry(t, endpoint).LoginApproval(invalidID).String(), invalidID) {
			t.Errorf("accepted id %q", invalidID)
		}
	}
}

func TestHumanLoginRequiresSecureTransport(t *testing.T) {
	_, _, err := HumanLogin(t.Context(), urlutil.Origin(urlutil.HTTP, testurl.ExampleHost).String(), foundry.DefaultTimeouts(), func(string, string) error {
		t.Fatal("insecure login displayed an approval URL")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("insecure login: %v", err)
	}
}

func TestHumanLoginTraceDoesNotDiscloseCredentials(t *testing.T) {
	id := strings.Repeat("a", 43)
	challenge, verifier := "", ""
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == foundryurl.Paths().CLIToken(id).Path {
			data, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			_ = r.Body.Close()
			r.Body = io.NopCloser(bytes.NewReader(data))
			var request map[string]string
			if err = json.Unmarshal(data, &request); err != nil {
				t.Error(err)
			}
			verifier = request["verifier"]
		}
		humanLoginHandler(t, &server, id, &challenge)(w, r)
	}))
	defer server.Close()
	var output bytes.Buffer
	ctx := logging.NewContext(t.Context(), logging.New(&output, logging.Options{Level: logging.LevelTrace}))
	token, _, err := HumanLogin(ctx, server.URL, foundry.DefaultTimeouts(), func(string, string) error { return nil })
	if err != nil || verifier == "" || token == "" {
		t.Fatalf("login failed: %v", err)
	}
	if output.Len() == 0 || strings.Contains(output.String(), token) || strings.Contains(output.String(), verifier) {
		t.Fatal("trace log disclosed login credentials or was empty")
	}
}
