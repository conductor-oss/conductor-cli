/*
 * Copyright 2026 Conductor Authors.
 * <p>
 * Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with
 * the License. You may obtain a copy of the License at
 * <p>
 * http://www.apache.org/licenses/LICENSE-2.0
 * <p>
 * Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on
 * an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the
 * specific language governing permissions and limitations under the License.
 */

package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/fang"
	"github.com/spf13/cobra"
)

func TestResolveLoginTarget(t *testing.T) {
	cases := []struct{ in, api, ui string }{
		{"https://developer.orkescloud.com", "https://developer.orkescloud.com/api", "https://developer.orkescloud.com"},
		{"https://developer.orkescloud.com/", "https://developer.orkescloud.com/api", "https://developer.orkescloud.com"},
		{"acme.orkesconductor.com", "https://acme.orkesconductor.com/api", "https://acme.orkesconductor.com"},
		{"https://acme.orkesconductor.com/api", "https://acme.orkesconductor.com/api", "https://acme.orkesconductor.com"},
		{"https://host.example/conductor/api/", "https://host.example/conductor/api", "https://host.example"},
		// A UI page pasted from the address bar: the path is not the API.
		{"https://acme.orkesconductor.com/executions", "https://acme.orkesconductor.com/api", "https://acme.orkesconductor.com"},
		{"https://acme.orkesconductor.com/workflowDef/my_flow?x=1", "https://acme.orkesconductor.com/api", "https://acme.orkesconductor.com"},
		// Normalized like the browser's Origin header, which the callback compares exactly.
		{"HTTPS://Acme.OrkesConductor.com", "https://acme.orkesconductor.com/api", "https://acme.orkesconductor.com"},
		{"https://acme.orkesconductor.com:443/api", "https://acme.orkesconductor.com/api", "https://acme.orkesconductor.com"},
		{"http://localhost:80", "http://localhost/api", "http://localhost"},
		{"http://localhost:5001", "http://localhost:5001/api", "http://localhost:5001"},
		{"http://[::1]:8080", "http://[::1]:8080/api", "http://[::1]:8080"},
	}
	for _, c := range cases {
		got, err := resolveLoginTarget(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if got.APIURL != c.api || got.UIOrigin != c.ui {
			t.Errorf("%s: got api=%s ui=%s, want api=%s ui=%s", c.in, got.APIURL, got.UIOrigin, c.api, c.ui)
		}
	}
	if _, err := resolveLoginTarget("ftp://x"); err == nil {
		t.Error("ftp scheme should be rejected")
	}
}

func TestDefaultLoginProfile(t *testing.T) {
	cases := map[string]string{
		"developer.orkescloud.com":        "developer",
		"acme.orkesconductor.com":         "acme",
		"jsm-test-ino.orkesconductor.net": "jsm-test-ino",
		"localhost":                       "local",
		"127.0.0.1":                       "local",
	}
	for host, want := range cases {
		if got := defaultLoginProfile(host); got != want {
			t.Errorf("%s: got %s, want %s", host, got, want)
		}
	}
}

func postCallback(h http.Handler, origin string, form neturl.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, loginCallbackPath, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const testUIOrigin = "https://acme.orkesconductor.com"

func goodCallbackForm() neturl.Values {
	return neturl.Values{"state": {"s3cr3t-state"}, "keyId": {"k1"}, "secret": {"v1"}, "appName": {"coding-agent"}}
}

// A page that posts return=1 is sent back to /cli/approve?result=… on its
// own origin, so conductor-ui shows the result.
func withReturn(v neturl.Values) neturl.Values {
	out := neturl.Values{"return": {"1"}}
	maps.Copy(out, v)
	return out
}

func redirectedTo(t *testing.T, rec *httptest.ResponseRecorder) neturl.Values {
	t.Helper()
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	loc, err := neturl.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if got := loc.Scheme + "://" + loc.Host + loc.Path; got != testUIOrigin+loginApprovePath {
		t.Fatalf("redirected to %s", loc)
	}
	return loc.Query()
}

func TestLoginCallbackRejects(t *testing.T) {
	const ui = testUIOrigin
	good := goodCallbackForm()

	t.Run("wrong state is rejected and counted", func(t *testing.T) {
		h := loginCallbackHandler("s3cr3t-state", ui)
		bad := neturl.Values{"state": {"nope"}, "keyId": {"k"}, "secret": {"s"}}
		if rec := postCallback(h, ui, bad); rec.Code != http.StatusForbidden {
			t.Fatalf("got %d", rec.Code)
		}
		if len(h.results) != 0 {
			t.Fatal("no result should be delivered")
		}
		if n := h.wrongStateCount(); n != 1 {
			t.Fatalf("wrong state count = %d", n)
		}
	})

	t.Run("another site's origin is rejected", func(t *testing.T) {
		h := loginCallbackHandler("s3cr3t-state", ui)
		if rec := postCallback(h, "https://evil.example", good); rec.Code != http.StatusForbidden {
			t.Fatalf("got %d", rec.Code)
		}
	})

	t.Run("GET is rejected", func(t *testing.T) {
		h := loginCallbackHandler("s3cr3t-state", ui)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, loginCallbackPath, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("got %d", rec.Code)
		}
	})
}

func TestLoginCallbackDelivers(t *testing.T) {
	const ui = testUIOrigin
	good := goodCallbackForm()

	// https -> http://127.0.0.1 is a downgrade: browsers send Origin: null.
	for _, origin := range []string{"null", "", ui} {
		t.Run("origin "+origin+" delivers once and waits for the outcome", func(t *testing.T) {
			h := loginCallbackHandler("s3cr3t-state", ui)
			done := make(chan *httptest.ResponseRecorder)
			go func() { done <- postCallback(h, origin, good) }()
			res := <-h.results
			if res.KeyID != "k1" || res.Secret != "v1" || res.AppName != "coding-agent" {
				t.Fatalf("got %+v", res)
			}
			res.finish(loginOutcome{status: http.StatusOK, title: "You're connected", body: "ok"})
			if rec := <-done; rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "connected") {
				t.Fatalf("got %d %s", rec.Code, rec.Body)
			}
			if rec := postCallback(h, origin, good); rec.Code != http.StatusConflict {
				t.Fatalf("second delivery: got %d", rec.Code)
			}
		})
	}

	t.Run("a rejected key is shown in the browser, not success", func(t *testing.T) {
		h := loginCallbackHandler("s3cr3t-state", ui)
		done := make(chan *httptest.ResponseRecorder)
		go func() { done <- postCallback(h, "null", good) }()
		res := <-h.results
		res.finish(loginOutcome{status: http.StatusBadGateway, title: "Not connected", body: "rejected"})
		rec := <-done
		if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "You&#39;re connected") {
			t.Fatalf("got %d %s", rec.Code, rec.Body)
		}
	})

	t.Run("the browser is not held past the reply wait", func(t *testing.T) {
		h := loginCallbackHandler("s3cr3t-state", ui)
		h.replyWait = 20 * time.Millisecond
		rec := postCallback(h, "null", good) // nobody calls finish
		if rec.Code != http.StatusAccepted || strings.Contains(rec.Body.String(), "connected") {
			t.Fatalf("got %d %s", rec.Code, rec.Body)
		}
		res := <-h.results
		res.finish(loginOutcome{}) // a late finish must not block
	})
}

func TestLoginCallbackBrowserErrors(t *testing.T) {
	const ui = testUIOrigin

	t.Run("denied is reported", func(t *testing.T) {
		h := loginCallbackHandler("s3cr3t-state", ui)
		rec := postCallback(h, "null", neturl.Values{"state": {"s3cr3t-state"}, "error": {"access_denied"}})
		if !strings.Contains(rec.Body.String(), "Cancelled") {
			t.Fatalf("got %s", rec.Body)
		}
		res := <-h.results
		if res.Err != "access_denied" {
			t.Fatalf("got %+v", res)
		}
		if got := browserError(res).Error(); got != "create-api-key failed (denied): access was denied in the browser" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("a failure in the page is reported with its description", func(t *testing.T) {
		h := loginCallbackHandler("s3cr3t-state", ui)
		postCallback(h, "null", neturl.Values{"state": {"s3cr3t-state"}, "error": {"key_create_failed"},
			"error_description": {"403 Forbidden\nnot allowed"}})
		got := browserError(<-h.results).Error()
		want := `create-api-key failed (approval_failed): the browser reported "key_create_failed" (the server didn't create an access key for the application): 403 Forbidden not allowed`
		if got != want {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("the right state but no key ends the wait", func(t *testing.T) {
		h := loginCallbackHandler("s3cr3t-state", ui)
		if rec := postCallback(h, "null", neturl.Values{"state": {"s3cr3t-state"}}); rec.Code != http.StatusBadRequest {
			t.Fatalf("got %d", rec.Code)
		}
		if got := browserError(<-h.results).Error(); !strings.HasPrefix(got, "create-api-key failed (missing_key): ") {
			t.Fatalf("got %q", got)
		}
	})
}

func TestLoginCallbackReturnResults(t *testing.T) {
	const ui = testUIOrigin
	good := goodCallbackForm()

	t.Run("return=1: connected redirects with the profile, never the key", func(t *testing.T) {
		h := loginCallbackHandler("s3cr3t-state", ui)
		done := make(chan *httptest.ResponseRecorder)
		go func() { done <- postCallback(h, "null", withReturn(good)) }()
		res := <-h.results
		res.finish(loginOutcome{status: http.StatusOK, result: resultConnected, profile: "acme"})
		rec := <-done
		q := redirectedTo(t, rec)
		if q.Get("result") != "connected" || q.Get("profile") != "acme" {
			t.Fatalf("query %v", q)
		}
		if loc := rec.Header().Get("Location"); strings.Contains(loc, "v1") || strings.Contains(loc, "k1") {
			t.Fatalf("key leaked into %s", loc)
		}
	})

	t.Run("return=1: a rejected key redirects as not_connected", func(t *testing.T) {
		h := loginCallbackHandler("s3cr3t-state", ui)
		done := make(chan *httptest.ResponseRecorder)
		go func() { done <- postCallback(h, "null", withReturn(good)) }()
		res := <-h.results
		res.finish(loginOutcome{status: http.StatusBadGateway, result: resultNotConnected})
		if q := redirectedTo(t, <-done); q.Get("result") != "not_connected" {
			t.Fatalf("query %v", q)
		}
	})

	t.Run("return=1: past the reply wait redirects as check_terminal", func(t *testing.T) {
		h := loginCallbackHandler("s3cr3t-state", ui)
		h.replyWait = 20 * time.Millisecond
		if q := redirectedTo(t, postCallback(h, "null", withReturn(good))); q.Get("result") != "check_terminal" {
			t.Fatalf("query %v", q)
		}
		(<-h.results).finish(loginOutcome{})
	})
}

func TestLoginCallbackReturnErrors(t *testing.T) {
	const ui = testUIOrigin
	good := goodCallbackForm()

	t.Run("return=1: denied redirects as cancelled", func(t *testing.T) {
		h := loginCallbackHandler("s3cr3t-state", ui)
		rec := postCallback(h, "null", withReturn(neturl.Values{"state": {"s3cr3t-state"}, "error": {"access_denied"}}))
		if q := redirectedTo(t, rec); q.Get("result") != "cancelled" {
			t.Fatalf("query %v", q)
		}
	})

	t.Run("return=1: a failure keeps only a known reason code", func(t *testing.T) {
		h := loginCallbackHandler("s3cr3t-state", ui)
		rec := postCallback(h, "null", withReturn(neturl.Values{"state": {"s3cr3t-state"},
			"error": {"key_create_failed"}, "error_description": {"403 Forbidden"}}))
		q := redirectedTo(t, rec)
		if q.Get("result") != "failed" || q.Get("reason") != "key_create_failed" || q.Has("error_description") {
			t.Fatalf("query %v", q)
		}

		h = loginCallbackHandler("s3cr3t-state", ui)
		rec = postCallback(h, "null", withReturn(neturl.Values{"state": {"s3cr3t-state"}, "error": {"<made up>"}}))
		if q := redirectedTo(t, rec); q.Get("result") != "failed" || q.Has("reason") {
			t.Fatalf("query %v", q)
		}
	})

	t.Run("return=1: a second answer redirects as already_answered", func(t *testing.T) {
		h := loginCallbackHandler("s3cr3t-state", ui)
		postCallback(h, "null", withReturn(neturl.Values{"state": {"s3cr3t-state"}, "error": {"access_denied"}}))
		if q := redirectedTo(t, postCallback(h, "null", withReturn(good))); q.Get("result") != "already_answered" {
			t.Fatalf("query %v", q)
		}
	})

	t.Run("return=1 with the wrong state gets no redirect", func(t *testing.T) {
		h := loginCallbackHandler("s3cr3t-state", ui)
		rec := postCallback(h, "null", withReturn(neturl.Values{"state": {"nope"}}))
		if rec.Code != http.StatusForbidden || rec.Header().Get("Location") != "" {
			t.Fatalf("got %d %v", rec.Code, rec.Header())
		}
	})
}

// Two approvals racing (a double-clicked Approve): exactly one is delivered,
// the other is told so at once, and nothing blocks. Run with -race.
func TestLoginCallbackConcurrentDoublePost(t *testing.T) {
	const ui = "https://acme.orkesconductor.com"
	good := neturl.Values{"state": {"s3cr3t-state"}, "keyId": {"k1"}, "secret": {"v1"}}
	for range 50 {
		h := loginCallbackHandler("s3cr3t-state", ui)
		var wg sync.WaitGroup
		codes := make(chan int, 2)
		for range 2 {
			wg.Go(func() {
				codes <- postCallback(h, "null", good).Code
			})
		}
		select {
		case res := <-h.results:
			res.finish(loginOutcome{status: http.StatusOK, title: "You're connected"})
		case <-time.After(5 * time.Second):
			t.Fatal("no delivery")
		}
		finished := make(chan struct{})
		go func() { wg.Wait(); close(finished) }()
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Fatal("a callback request hung")
		}
		close(codes)
		got := map[int]int{}
		for c := range codes {
			got[c]++
		}
		if got[http.StatusOK] != 1 || got[http.StatusConflict] != 1 {
			t.Fatalf("codes = %v", got)
		}
		if len(h.results) != 0 {
			t.Fatal("a second result leaked into the channel")
		}
	}
}

// The login server shuts down promptly even with a request still held open.
func TestShutdownLoginServerNeverHangs(t *testing.T) {
	h := loginCallbackHandler("s3cr3t-state", "https://x")
	h.replyWait = time.Hour
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	go func() {
		form := neturl.Values{"state": {"s3cr3t-state"}, "keyId": {"k"}, "secret": {"s"}}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost,
			"http://"+ln.Addr().String()+loginCallbackPath, strings.NewReader(form.Encode()))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}()
	<-h.results // delivered; nobody ever calls finish
	done := make(chan struct{})
	go func() { shutdownLoginServer(srv); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("shutdown hung")
	}
}

func withLoginKeyCheck(t *testing.T, f func(apiURL, keyID, secret string) error) {
	old := checkLoginKey
	checkLoginKey = f
	t.Cleanup(func() { checkLoginKey = old })
}

func TestSaveVerifiedProfileRejectedKeyKeepsExistingProfile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-acme.yaml")
	original := []byte("server: https://acme.orkesconductor.com/api\nauth-key: old\nauth-secret: old-secret\n# hand edited\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	withLoginKeyCheck(t, func(string, string, string) error { return errors.New("{\"message\": \"bad\"}\n") })

	_, err := saveVerifiedProfile(dir, "acme", "https://acme.orkesconductor.com/api", "k2", "bad")
	if err == nil {
		t.Fatal("expected an error")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "create-api-key failed (key_rejected): ") || !strings.Contains(msg, `the existing profile "acme" was kept unchanged`) {
		t.Fatalf("got %q", msg)
	}
	if strings.Contains(msg, "\n") {
		t.Fatalf("error must be one line: %q", msg)
	}
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, original) {
		t.Fatalf("profile changed:\n%s", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("leftover files: %v", entries)
	}
}

func TestSaveVerifiedProfileRejectedKeyWithoutProfile(t *testing.T) {
	dir := t.TempDir()
	withLoginKeyCheck(t, func(string, string, string) error { return errors.New("401") })
	_, err := saveVerifiedProfile(dir, "acme", "https://a/api", "k", "s")
	if err == nil || !strings.Contains(err.Error(), "no profile was saved") {
		t.Fatalf("got %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("files written: %v", entries)
	}
}

func TestSaveVerifiedProfileReplacesAtomically0600(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config-acme.yaml")
	//nolint:gosec // A looser existing file, to show the replacement is 0600.
	if err := os.WriteFile(path, []byte("auth-secret: old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	checked := false
	withLoginKeyCheck(t, func(api, id, secret string) error {
		checked = true
		if api != "https://a/api" || id != "k" || secret != "s" {
			t.Errorf("checked %s %s %s", api, id, secret)
		}
		return nil
	})
	got, err := saveVerifiedProfile(dir, "acme", "https://a/api", "k", "s")
	if err != nil || got != path || !checked {
		t.Fatalf("got %q %v checked=%v", got, err, checked)
	}
	fi, _ := os.Stat(path)
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	data, _ := os.ReadFile(path)
	for _, want := range []string{"server: https://a/api", "server-type: Enterprise", "auth-key: k", "auth-secret: s"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("missing %q in\n%s", want, data)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("leftover files: %v", entries)
	}
}

// The real check posts the key to <api>/token.
func TestCheckLoginKeyAgainstServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/text/token":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("hello"))
		case r.URL.Path == "/empty/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
		case r.URL.Path != "/api/token" || !strings.Contains(string(body), `"keySecret":"good"`):
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"bad key"}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"t"}`))
		}
	}))
	defer srv.Close()
	if err := checkLoginKey(srv.URL+"/api", "k", "good"); err != nil {
		t.Fatalf("good key: %v", err)
	}
	if err := checkLoginKey(srv.URL+"/api", "k", "bad"); err == nil {
		t.Fatal("bad key accepted")
	}
	// Not the API: no panic, no false success.
	if err := checkLoginKey(srv.URL+"/text", "k", "good"); err == nil {
		t.Fatal("text/plain response accepted")
	}
	if err := checkLoginKey(srv.URL+"/empty", "k", "good"); err == nil {
		t.Fatal("empty token accepted")
	}
}

func TestCreateAPIKeyErrorFormat(t *testing.T) {
	e := &createAPIKeyError{Code: "timeout", Detail: "no answer from the browser after 5m0s", Hint: "hint"}
	if got := e.Error(); got != "create-api-key failed (timeout): no answer from the browser after 5m0s\nhint" {
		t.Fatalf("got %q", got)
	}
	if got := oneLine("a\n  b\tc"); got != "a b c" {
		t.Fatalf("got %q", got)
	}
}

func TestValidAppName(t *testing.T) {
	for _, ok := range []string{"default_app", "coding-agent", "Billing Agent 2", "a", "x.y-z_1"} {
		if !validAppName(ok) {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"", " lead", "-dash", "a/b", "a&b", "a?b", strings.Repeat("a", 65), "tab\tname"} {
		if validAppName(bad) {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

func TestCreateAPIKeyCommandShape(t *testing.T) {
	if createAPIKeyCmd.Use != "create-api-key" {
		t.Fatalf("Use = %q", createAPIKeyCmd.Use)
	}
	f := createAPIKeyCmd.Flags().Lookup("name")
	if f == nil || f.DefValue != defaultAppName || defaultAppName != "default_app" {
		t.Fatalf("--name flag default: %+v", f)
	}
	if createAPIKeyCmd.Parent() != authCmd || authCmd.Parent() != rootCmd {
		t.Fatal("create-api-key must be `conductor auth create-api-key`")
	}
	if !localOnlyCommands["auth"] || localOnlyCommands["create-app"] || localOnlyCommands["login"] {
		t.Fatal("auth must be local-only; create-app and login gone")
	}
	// create-api-key's failures are one line; other commands keep their usage.
	if !createAPIKeyCmd.SilenceUsage || rootCmd.SilenceUsage || workflowCmd.SilenceUsage {
		t.Fatal("SilenceUsage must be set on create-api-key only")
	}
}

// orkesServer stands in for a server: the API answers apiStatus to anything
// under /api (401 is Orkes without credentials, 404 is OSS), and /context.js
// answers ctxStatus with body.
func orkesServer(t *testing.T, apiStatus, ctxStatus int, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/"):
			if r.Header.Get("Authorization") != "" || r.Header.Get("X-Authorization") != "" {
				t.Errorf("the OSS probe sent credentials")
			}
			w.WriteHeader(apiStatus)
		case r.URL.Path == "/context.js":
			w.Header().Set("Content-Type", "application/javascript")
			w.WriteHeader(ctxStatus)
			_, _ = io.WriteString(w, body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func contextJSServer(t *testing.T, status int, body string) *httptest.Server {
	return orkesServer(t, http.StatusUnauthorized, status, body)
}

const noApprovalPageLine = "create-api-key failed (no_approval_page): this Conductor server doesn't offer CLI sign-in; create an access key in Access Control → Applications"

func TestCheckCLIApproval(t *testing.T) {
	pass := []struct{ name, body string }{
		{"boolean true", `window.conductor = {"AUTH_DOMAIN": "x", "CLI_APPROVAL": true, "OTHER": 1};`},
		{"string true", `window.conductor = {"PLAYGROUND": "false", "CLI_APPROVAL": "true"};`},
		{"bare key, spaces", "window.conductor = {\n  CLI_APPROVAL :  true,\n};"},
		{"single quotes", `window.conductor = {'CLI_APPROVAL': 'true'};`},
	}
	for _, c := range pass {
		t.Run(c.name, func(t *testing.T) {
			srv := contextJSServer(t, http.StatusOK, c.body)
			if err := checkCLIApproval(context.Background(), srv.URL); err != nil {
				t.Fatalf("got %v", err)
			}
		})
	}

	// CLI_APPROVAL present but not true: the plain line, no reason.
	for _, body := range []string{
		`window.conductor = {"CLI_APPROVAL": false};`,
		`window.conductor = {"CLI_APPROVAL": "false"};`,
		`window.conductor = {"CLI_APPROVAL": ""};`,
		`window.conductor = {"CLI_APPROVAL": "truer"};`,
	} {
		t.Run("not true: "+body, func(t *testing.T) {
			srv := contextJSServer(t, http.StatusOK, body)
			err := checkCLIApproval(context.Background(), srv.URL)
			if err == nil || err.Error() != noApprovalPageLine {
				t.Fatalf("got %v", err)
			}
		})
	}

	// Couldn't read the setting: the same first line, the reason on the next.
	unconfirmed := func(t *testing.T, err error, reason string) {
		t.Helper()
		if err == nil {
			t.Fatal("expected no_approval_page")
		}
		lines := strings.Split(err.Error(), "\n")
		if len(lines) != 2 || lines[0] != noApprovalPageLine ||
			!strings.HasPrefix(lines[1], "Couldn't confirm CLI sign-in: ") || !strings.Contains(lines[1], reason) {
			t.Fatalf("got %q", err.Error())
		}
	}
	t.Run("key missing", func(t *testing.T) {
		// PLAYGROUND alone (Developer Edition before CLI_APPROVAL) is not enough.
		srv := contextJSServer(t, http.StatusOK, `window.conductor = {"PLAYGROUND": "true", "NOT_CLI_APPROVAL": true, "CLI_APPROVAL_X": true};`)
		unconfirmed(t, checkCLIApproval(context.Background(), srv.URL), "has no CLI_APPROVAL setting")
	})
	t.Run("404", func(t *testing.T) {
		srv := contextJSServer(t, http.StatusNotFound, `{"CLI_APPROVAL": true}`)
		unconfirmed(t, checkCLIApproval(context.Background(), srv.URL), "returned 404")
	})
	t.Run("server error", func(t *testing.T) {
		srv := contextJSServer(t, http.StatusInternalServerError, "")
		unconfirmed(t, checkCLIApproval(context.Background(), srv.URL), "returned 500")
	})
	t.Run("network error", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		addr := srv.URL
		srv.Close()
		unconfirmed(t, checkCLIApproval(context.Background(), addr), "could not read "+addr+"/context.js")
	})
	t.Run("unreadable body", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "1000")
			_, _ = io.WriteString(w, `{"CLI_`) // then the connection drops
		}))
		defer srv.Close()
		unconfirmed(t, checkCLIApproval(context.Background(), srv.URL), "could not read")
	})
	t.Run("times out", func(t *testing.T) {
		withCheckTimeout(t, 50*time.Millisecond)
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
		defer srv.Close()
		defer close(release)
		unconfirmed(t, checkCLIApproval(context.Background(), srv.URL), "could not read")
	})
}

func withCheckTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	old := createAPIKeyCheckTimeout
	createAPIKeyCheckTimeout = d
	t.Cleanup(func() { createAPIKeyCheckTimeout = old })
}

func TestCheckNotOSS(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusNoContent, http.StatusNotFound} {
		t.Run("OSS "+http.StatusText(status), func(t *testing.T) {
			srv := orkesServer(t, status, http.StatusOK, "")
			err := checkNotOSS(context.Background(), srv.URL+"/api")
			if err == nil || !strings.HasPrefix(err.Error(),
				"create-api-key failed (oss_server): this is open-source Conductor; it needs no access key\n") {
				t.Fatalf("got %v", err)
			}
		})
	}
	// Orkes, or anything the probe can't classify: context.js decides.
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusInternalServerError, http.StatusBadGateway} {
		t.Run("not OSS "+http.StatusText(status), func(t *testing.T) {
			srv := orkesServer(t, status, http.StatusOK, "")
			if err := checkNotOSS(context.Background(), srv.URL+"/api"); err != nil {
				t.Fatalf("got %v", err)
			}
		})
	}
	// A UI or proxy answering with HTML (e.g. an SPA fallback) is not OSS.
	for _, status := range []int{http.StatusOK, http.StatusNotFound} {
		t.Run("HTML "+http.StatusText(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(status)
				_, _ = fmt.Fprint(w, "<!doctype html><div id=root></div>")
			}))
			defer srv.Close()
			if err := checkNotOSS(context.Background(), srv.URL+"/api"); err != nil {
				t.Fatalf("got %v", err)
			}
		})
	}
	t.Run("unreachable", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		addr := srv.URL
		srv.Close()
		if err := checkNotOSS(context.Background(), addr+"/api"); err != nil {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("times out", func(t *testing.T) {
		withCheckTimeout(t, 50*time.Millisecond)
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
		defer srv.Close()
		defer close(release)
		if err := checkNotOSS(context.Background(), srv.URL+"/api"); err != nil {
			t.Fatalf("got %v", err)
		}
	})
}

// runCreateAPIKeyAgainst runs create-api-key against server with the listener and the
// browser replaced by recorders. It returns the error, whether each started,
// and the URL the browser was asked to open.
func runCreateAPIKeyAgainst(t *testing.T, server string, name ...string) (listened, opened bool, openedURL string, err error) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	oldListen, oldOpen, oldTimeout, oldName := loginListen, openBrowser, loginTimeout, apiKeyAppName
	t.Cleanup(func() {
		loginListen, openBrowser, loginTimeout, apiKeyAppName = oldListen, oldOpen, oldTimeout, oldName
	})
	loginListen = func(network, addr string) (net.Listener, error) {
		listened = true
		return (&net.ListenConfig{}).Listen(context.Background(), network, addr)
	}
	openBrowser = func(u string) error { opened = true; openedURL = u; return nil }
	loginTimeout = 10 * time.Millisecond

	c := &cobra.Command{Use: "create-api-key", RunE: runCreateAPIKey}
	c.SetContext(context.Background())
	c.Flags().String("server", "", "")
	c.Flags().String("profile", "", "")
	c.Flags().StringVar(&apiKeyAppName, "name", defaultAppName, "")
	if setErr := c.Flags().Set("server", server); setErr != nil {
		t.Fatal(setErr)
	}
	for _, n := range name {
		if setErr := c.Flags().Set("name", n); setErr != nil {
			t.Fatal(setErr)
		}
	}
	err = runCreateAPIKey(c, nil)
	return listened, opened, openedURL, err
}

func TestCreateAPIKeyStopsBeforeListenerAndBrowserWithoutCLIApproval(t *testing.T) {
	for name, body := range map[string]string{
		"false":                  `window.conductor = {"CLI_APPROVAL": false};`,
		"missing":                `window.conductor = {};`,
		"developer edition only": `window.conductor = {"PLAYGROUND": "true"};`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := contextJSServer(t, http.StatusOK, body)
			listened, opened, _, err := runCreateAPIKeyAgainst(t, srv.URL+"/api")
			if err == nil || !strings.HasPrefix(err.Error(), noApprovalPageLine) {
				t.Fatalf("got %v", err)
			}
			if listened || opened {
				t.Fatalf("listened=%v opened=%v", listened, opened)
			}
		})
	}
}

func TestCreateAPIKeyStopsBeforeListenerAndBrowserOnOSS(t *testing.T) {
	// Even with CLI_APPROVAL true, an API that answers without credentials is OSS.
	srv := orkesServer(t, http.StatusNotFound, http.StatusOK, `window.conductor = {"CLI_APPROVAL": "true"};`)
	listened, opened, _, err := runCreateAPIKeyAgainst(t, srv.URL)
	if err == nil || !strings.HasPrefix(err.Error(), "create-api-key failed (oss_server): ") {
		t.Fatalf("got %v", err)
	}
	if listened || opened {
		t.Fatalf("listened=%v opened=%v", listened, opened)
	}
}

func TestCreateAPIKeyOpensTheApprovalPage(t *testing.T) {
	srv := contextJSServer(t, http.StatusOK, `window.conductor = {"CLI_APPROVAL": "true"};`)
	listened, opened, openedURL, err := runCreateAPIKeyAgainst(t, srv.URL)
	// It gets as far as waiting for the browser, which never answers here.
	if err == nil || !strings.HasPrefix(err.Error(), "create-api-key failed (timeout): ") {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), "setup=key") || !strings.Contains(err.Error(), "Access Control → Applications") {
		t.Fatalf("timeout hint: %q", err.Error())
	}
	if !listened || !opened {
		t.Fatalf("listened=%v opened=%v", listened, opened)
	}
	checkApprovalURL(t, openedURL, srv.URL)
}

// checkApprovalURL fails unless openedURL is origin's /cli/approve page with
// exactly app=default_app, a port and a 43-character state.
func checkApprovalURL(t *testing.T, openedURL, origin string) {
	t.Helper()
	u, err := neturl.Parse(openedURL)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme+"://"+u.Host != origin || u.Path != "/cli/approve" {
		t.Fatalf("opened %q", openedURL)
	}
	q := u.Query()
	if q.Get("app") != "default_app" || q.Get("port") == "" || len(q.Get("state")) != 43 ||
		q.Has("setup") || q.Has("launchpad") || len(q) != 3 {
		t.Fatalf("opened %q", openedURL)
	}
}

// captureStdout returns what f prints to os.Stdout.
func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	out := make(chan string)
	go func() {
		var b bytes.Buffer
		_, _ = io.Copy(&b, r)
		out <- b.String()
	}()
	defer func() { os.Stdout = old }()
	f()
	_ = w.Close()
	os.Stdout = old
	return <-out
}

func TestCreateAPIKeyNamesTheApplicationBeforeTheBrowser(t *testing.T) {
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"default", nil, "Application: default_app (reuses yours, or creates it; use --name <app> for another)\n"},
		{"explicit default", []string{"default_app"}, "Application: default_app (reuses yours, or creates it)\n"},
		{"chosen", []string{"billing-agent"}, "Application: billing-agent (reuses yours, or creates it)\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := contextJSServer(t, http.StatusOK, `window.conductor = {"CLI_APPROVAL": "true"};`)
			var openedURL string
			out := captureStdout(t, func() {
				_, _, openedURL, _ = runCreateAPIKeyAgainst(t, srv.URL, c.args...)
			})
			at := strings.Index(out, c.want)
			if at < 0 || strings.Count(out, "Application: ") != 1 {
				t.Fatalf("want %q once in:\n%s", c.want, out)
			}
			if opening := strings.Index(out, "Opening "); opening < 0 || opening < at {
				t.Fatalf("the application line must come before the browser opens:\n%s", out)
			}
			wantApp := "default_app"
			if len(c.args) > 0 {
				wantApp = c.args[0]
			}
			if u, err := neturl.Parse(openedURL); err != nil || u.Query().Get("app") != wantApp {
				t.Fatalf("opened %q", openedURL)
			}
		})
	}
}

func TestCreateAPIKeyHelpExampleShowsName(t *testing.T) {
	if !strings.Contains(createAPIKeyCmd.Example, "conductor auth create-api-key --name default_app") {
		t.Fatalf("Example: %s", createAPIKeyCmd.Example)
	}
}

func TestBrowserErrorCodes(t *testing.T) {
	for _, c := range []struct{ code, desc, want string }{
		{"access_denied", "", "create-api-key failed (denied): access was denied in the browser"},
		{"denied", "", "create-api-key failed (denied): access was denied in the browser"},
		{"missing_key", "", "create-api-key failed (missing_key): the browser answered without a key"},
		{"role_assign_failed", "403 Forbidden",
			`create-api-key failed (approval_failed): the browser reported "role_assign_failed" (your account couldn't add roles to the application; ask an admin, or use an existing key): 403 Forbidden`},
		{"app_create_failed", "", `create-api-key failed (approval_failed): the browser reported "app_create_failed" (your account couldn't create the application; ask an admin, or use an existing key)`},
		{"key_create_failed", "", `create-api-key failed (approval_failed): the browser reported "key_create_failed" (the server didn't create an access key for the application)`},
		{"access_management_disabled", "", `create-api-key failed (approval_failed): the browser reported "access_management_disabled" (access management (applications and access keys) is turned off on this server; ask an admin)`},
		{"unauthorized", "", `create-api-key failed (approval_failed): the browser reported "unauthorized" (the browser session isn't signed in or has expired; sign in and run 'conductor auth create-api-key' again)`},
		{"something_new", "x", `create-api-key failed (approval_failed): the browser reported "something_new": x`},
	} {
		t.Run(c.code, func(t *testing.T) {
			if got := browserError(loginResult{Err: c.code, ErrDetail: c.desc}).Error(); got != c.want {
				t.Fatalf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

// Fang styles errors into a padded block; create-api-key's must stay plain so the first line is exact.
func TestCreateAPIKeyErrorHandlerPrintsPlainFirstLine(t *testing.T) {
	for _, tc := range []struct {
		label string
		err   error
		want  string
	}{
		{"plain", createAPIKeyFail("invalid_name", "bad %q", "x!"), "Error: create-api-key failed (invalid_name): bad \"x!\"\n"},
		{"with hint", &createAPIKeyError{Code: "timeout", Detail: "no answer", Hint: "Run it again."},
			"Error: create-api-key failed (timeout): no answer\nRun it again.\n"},
		{"wrapped", fmt.Errorf("context: %w", createAPIKeyFail("denied", "access was denied")),
			"Error: create-api-key failed (denied): access was denied\n"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			var out bytes.Buffer
			createAPIKeyErrorHandler(&out, fang.Styles{}, tc.err)
			if out.String() != tc.want {
				t.Fatalf("got  %q\nwant %q", out.String(), tc.want)
			}
		})
	}
	var out bytes.Buffer
	createAPIKeyErrorHandler(&out, fang.Styles{}, errors.New("workflow not found"))
	if strings.HasPrefix(out.String(), "Error: ") || !strings.Contains(out.String(), "workflow not found") {
		t.Fatalf("other errors must keep Fang's rendering: %q", out.String())
	}
}
