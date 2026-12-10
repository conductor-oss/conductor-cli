package auth

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

var issuer = "https://foundry.example"

func jwt(exp time.Time, sequence int32) string {
	return "header." + base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, `{"exp":%d,"sub":"key","sequence":%d}`, exp.Unix(), sequence)) + ".signature"
}
func stateDirs(t *testing.T) config.Directories {
	t.Helper()
	return config.Directories{StateHome: t.TempDir()}
}
func mustStore(t *testing.T, dirs config.Directories) *store {
	t.Helper()
	s, e := newStore(dirs)
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func mustResolve(t *testing.T, r *Resolver, in config.Auth) *Session {
	t.Helper()
	s, e := r.Resolve(in)
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func mustToken(t *testing.T, s *Session) string {
	t.Helper()
	v, e := s.Token(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	return v
}

type fakeResolver struct {
	*Resolver
	now time.Time
}

func newFakeResolver(dirs config.Directories) *fakeResolver {
	f := &fakeResolver{now: time.Now()}
	f.Resolver = &Resolver{store: sync.OnceValues(func() (*store, error) { return newStore(dirs) }), now: func() time.Time { return f.now }}
	return f
}

func TestEnvironmentCredentialNeverTouchesStore(t *testing.T) {
	r := &Resolver{now: time.Now, store: func() (*store, error) { t.Fatal("environment credential accessed state"); return nil, nil }}
	s := mustResolve(t, r, config.Auth{HasToken: true, Token: "single-key"})
	if mustToken(t, s) != "single-key" || s.Identity().Renewable {
		t.Fatal("credential was exchanged")
	}
	s.Invalidate("different")
	if mustToken(t, s) != "single-key" {
		t.Fatal("unrelated invalidation")
	}
	s.Invalidate("single-key")
	if _, e := s.Token(context.Background()); e == nil {
		t.Fatal("reused revoked credential")
	}
	for _, token := range []string{"", "unsafe\nheader", "has spaces"} {
		s, e := r.Resolve(config.Auth{HasToken: true, Token: token})
		if e == nil {
			_, e = s.Token(context.Background())
		}
		if e == nil {
			t.Fatal("invalid token accepted")
		}
	}
}
func TestLoginVerifiesBeforeSavingAndReusesUntilRevoked(t *testing.T) {
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/users/me" || r.Header.Get("Authorization") != "Bearer single-key" {
			t.Error("unexpected authentication request")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"id":"app:key","kind":"API_KEY"}`))
	}))
	defer server.Close()
	dirs := stateDirs(t)
	r := NewResolver(dirs, foundry.DefaultTimeouts())
	in := config.Auth{FoundryURL: server.URL, HasToken: true, Token: "single-key"}
	status = http.StatusForbidden
	if _, e := r.Login(context.Background(), in, true); e == nil {
		t.Fatal("saved denied identity")
	}
	entries, _ := mustStore(t, dirs).list()
	if len(entries) != 0 {
		t.Fatal("denied login wrote state")
	}
	status = http.StatusOK
	s, e := r.Login(context.Background(), in, true)
	if e != nil {
		t.Fatal(e)
	}
	stat, e := os.Stat(s.file)
	if e != nil || stat.Mode().Perm() != 0600 {
		t.Fatal("credential file not private")
	}
	saved := mustResolve(t, r, config.Auth{FoundryURL: server.URL})
	if mustToken(t, saved) != "single-key" {
		t.Fatal("saved key changed")
	}
	saved.Invalidate("single-key")
	if _, e = saved.Token(context.Background()); e == nil {
		t.Fatal("revoked key reused")
	}
	entries, _ = mustStore(t, dirs).list()
	if len(entries) != 0 {
		t.Fatal("rejected saved key retained")
	}
}
func TestExpiredSavedCredentialAndAmbiguousSelection(t *testing.T) {
	dirs := stateDirs(t)
	f := newFakeResolver(dirs)
	s := mustStore(t, dirs)
	for _, id := range []string{"first", "second"} {
		_, e := s.write(record{Version: recordVersion, Issuer: issuer, KeyID: id, Token: jwt(f.now.Add(time.Minute), 1)})
		if e != nil {
			t.Fatal(e)
		}
	}
	if _, e := f.Resolve(config.Auth{FoundryURL: issuer}); e == nil {
		t.Fatal("guessed unassociated session")
	}
	session := mustResolve(t, f.Resolver, config.Auth{FoundryURL: issuer, KeyID: "first"})
	f.now = f.now.Add(2 * time.Minute)
	if _, e := session.Token(context.Background()); e == nil || !strings.Contains(e.Error(), "conductor deployments login --token TOKEN") {
		t.Fatal("missing replacement instructions")
	}
	rows, e := f.List(config.Auth{FoundryURL: issuer, KeyID: "first"})
	if e != nil || len(rows) != 2 {
		t.Fatal("session listing failed")
	}
	removed, e := f.Logout(config.Auth{}, true)
	if e != nil || len(removed) != 2 {
		t.Fatal("logout failed")
	}
}
