package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/conductoroauthderiv"
	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

// Resolver turns raw inputs into the Session an invocation uses. Handlers are
// consulted in order and the first that claims the inputs decides; resolution
// itself never contacts a server.
type Resolver struct {
	timeouts foundry.Timeouts
	store    func() (*store, error)
	now      func() time.Time
}

func NewResolver(dirs config.Directories, timeouts foundry.Timeouts) *Resolver {
	return &Resolver{timeouts: timeouts,
		store: sync.OnceValues(func() (*store, error) { return newStore(dirs) }),
		now:   time.Now,
	}
}

type handler interface {
	// claims reports whether the handler owns these inputs.
	claims(*request) bool
	// resolve builds the session for inputs the handler claimed.
	resolve(*request) (*Session, error)
}

func (r *Resolver) handlers() []handler {
	return []handler{environmentToken{}, savedSession{}, anonymous{}}
}

// request is the input shared by the handlers of one resolution.
type request struct {
	inputs   config.Auth
	resolver *Resolver
	// stateless hides the store so that no state file is read or written.
	stateless bool
	entries   func() ([]Entry, error)
}

func (r *Resolver) request(inputs config.Auth, stateless bool) *request {
	req := &request{inputs: inputs, resolver: r, stateless: stateless}
	req.entries = sync.OnceValues(func() ([]Entry, error) {
		s, err := req.store()
		if err != nil || s == nil {
			return nil, err
		}
		return s.list()
	})
	return req
}

// store returns nil when state files are unavailable or disallowed.
func (req *request) store() (*store, error) {
	if req.stateless {
		return nil, nil
	}
	return req.resolver.store()
}

func (req *request) session(source, issuer, keyID string) *Session {
	return &Session{source: source, issuer: issuer, keyID: keyID, now: req.resolver.now, foundryURL: req.inputs.FoundryURL, bindEndpoint: req.inputs.KeyID != ""}
}

// Resolve selects the identity for the inputs.
func (r *Resolver) Resolve(inputs config.Auth) (*Session, error) {
	req := r.request(inputs, false)
	for _, h := range r.handlers() {
		if h.claims(req) {
			return h.resolve(req)
		}
	}
	return nil, fault.New(1, "no authentication handler claimed the inputs")
}

// Login saves a supplied API key or reuses the selected saved session.
// With persist=false, supplied credentials never read or write the session store.
func (r *Resolver) Login(ctx context.Context, inputs config.Auth, persist bool) (*Session, error) {
	req := r.request(inputs, !persist)
	var session *Session
	var err error
	if inputs.HasToken {
		session, err = tokenSession(req, "API key", "run conductor deployments login --token TOKEN or set FOUNDRY_TOKEN; see conductor deployments login --help")
		if err != nil {
			return nil, err
		}
		if _, err = session.Token(ctx); err != nil {
			return nil, err
		}
		session.issuer = foundry.NormalizeEndpoint(inputs.FoundryURL)
		if session.issuer == "" {
			return nil, fault.New(2, "Foundry URL is required")
		}
		// Use a non-secret stable selector, including for opaque credentials.
		session.keyID = fmt.Sprintf("key:%x", sha256.Sum256([]byte(inputs.Token)))
		session.source = SourceSession
	} else {
		req.stateless = false
		session, err = savedSession{}.resolve(req)
		if err != nil {
			return nil, err
		}
		if _, err = session.Token(ctx); err != nil {
			return nil, err
		}
	}
	// Validate with Foundry before persisting or changing the selected account.
	if _, err = session.Inspect(ctx, r.timeouts); err != nil {
		return nil, err
	}
	if persist {
		session.store, err = r.store()
		if err != nil {
			return nil, err
		}
		err = session.bind()
	}
	return session, err
}

// environmentToken uses FOUNDRY_TOKEN as given and never touches state files.
type environmentToken struct{}

func (environmentToken) claims(req *request) bool { return req.inputs.HasToken }

func (environmentToken) resolve(req *request) (*Session, error) {
	return tokenSession(req, "FOUNDRY_TOKEN", "replace it or unset it to use a saved session; see conductor deployments login --help")
}

func tokenSession(req *request, label, advice string) (*Session, error) {
	token := req.inputs.Token
	if strings.TrimSpace(token) == "" {
		err := fault.New(2, label+" is set but empty")
		err.Hint = advice
		return nil, err
	}
	s := req.session(SourceEnvironment, "", "")
	s.label, s.advice = label, advice
	// An unusable token is reported by Token, so conductor deployments identity can still describe it.
	if !conductoroauthderiv.WellFormed(token) {
		s.problem = fault.New(5, label+" is invalid; "+advice)
		return s, nil
	}
	s.token, s.expiry = token, conductoroauthderiv.Expiry(token)
	return s, nil
}

func availableStore(req *request) *store {
	s, err := req.store()
	if err != nil {
		return nil
	}
	return s
}

// savedSession uses a session saved by conductor deployments login.
// FOUNDRY_KEY_ID and the Foundry URL select among several.
type savedSession struct{}

func (savedSession) claims(req *request) bool {
	if req.inputs.KeyID != "" {
		return true
	}
	entries, _ := req.entries()
	return len(usable(entries, selector{})) > 0
}

func (savedSession) resolve(req *request) (*Session, error) {
	entries, err := req.entries()
	if err != nil {
		return nil, err
	}
	matches := selectedEntries(entries, req.inputs)
	switch len(matches) {
	case 0:
		err := fault.New(5, "no saved session for "+selectionDescription(req.inputs)+"; run conductor deployments login")
		err.Hint = loginHint
		return nil, err
	case 1:
		e := matches[0]
		s := req.session(SourceSession, e.Issuer, e.KeyID)
		s.label, s.advice = "saved session for "+describe(e.Issuer, e.KeyID), "run conductor deployments login --token TOKEN --foundry-url "+e.Issuer
		if strings.HasPrefix(e.KeyID, "human:") {
			s.label, s.advice = "human session", "run conductor deployments sso login --foundry-url "+e.Issuer
		}
		s.file = e.File
		s.adopt(e.Token, e.Expiry)
		s.store = availableStore(req)
		return s, nil
	}
	return nil, fault.New(2, strconv.Itoa(len(matches))+" saved sessions match; set FOUNDRY_KEY_ID and --foundry-url to choose one, or run conductor deployments identity list")
}

// anonymous sends requests without credentials.
type anonymous struct{}

func (anonymous) claims(*request) bool { return true }

func (anonymous) resolve(req *request) (*Session, error) {
	return req.session(SourceNone, "", ""), nil
}

// selector narrows saved sessions by the issuer and key ID that are present.
type selector struct{ issuer, keyID string }

func newSelector(in config.Auth) selector {
	return selector{issuer: foundry.NormalizeEndpoint(in.FoundryURL), keyID: strings.TrimSpace(in.KeyID)}
}

func (s selector) empty() bool { return s.issuer == "" && s.keyID == "" }

func (s selector) matches(e Entry) bool {
	return (s.issuer == "" || s.issuer == e.Issuer) && (s.keyID == "" || s.keyID == e.KeyID)
}

func (s selector) String() string { return describe(s.issuer, s.keyID) }

func describe(issuer, keyID string) string {
	switch {
	case keyID != "" && issuer != "":
		return "key ID " + keyID + " at " + issuer
	case keyID != "":
		return "key ID " + keyID
	case issuer != "":
		return "issuer " + issuer
	}
	return "any key"
}

// usable returns the readable entries a selector accepts, expired ones included.
func usable(entries []Entry, sel selector) []Entry {
	var matches []Entry
	for _, e := range entries {
		if e.Problem == nil && sel.matches(e) {
			matches = append(matches, e)
		}
	}
	return matches
}

// Listing is one row of conductor deployments identity list.
type Listing struct {
	Identity
	Selected bool `json:"selected"`
}

// List reports every saved session plus any identity that lives only in the
// environment, marking the one Resolve would use. It contacts no server.
func (r *Resolver) List(inputs config.Auth) ([]Listing, error) {
	req := r.request(inputs, false)
	entries, err := req.entries()
	if err != nil {
		return nil, err
	}
	// A failed resolution selects nothing; conductor deployments identity show explains it.
	selected, _ := r.Resolve(inputs)
	rows := []Listing{}
	for _, e := range entries {
		if selected != nil && selected.file == e.File {
			rows = append(rows, Listing{Identity: selected.Identity(), Selected: true})
			continue
		}
		rows = append(rows, Listing{Identity: entryIdentity(e, r.now())})
	}
	if selected != nil && selected.file == "" && selected.source != SourceNone {
		rows = append(rows, Listing{Identity: selected.Identity(), Selected: true})
	}
	return rows, nil
}

func entryIdentity(e Entry, now time.Time) Identity {
	id := Identity{Source: SourceSession, Issuer: e.Issuer, KeyID: e.KeyID, File: e.File, Status: StatusValid}
	if strings.HasPrefix(e.KeyID, "human:") {
		id.KeyID = ""
	}
	switch {
	case e.Problem != nil:
		id.Status, id.Problem = StatusInvalid, e.Problem.Error()
	case conductoroauthderiv.Expired(e.Expiry, now):
		id.Status = StatusExpired
	}
	if e.Token != "" {
		id.Subject = conductoroauthderiv.ParseClaims(e.Token).Subject
	}
	if !e.Expiry.IsZero() {
		expiry := e.Expiry
		id.ExpiresAt = &expiry
	}
	return id
}

// Logout removes the saved session the inputs select, or every session file
// with all. FOUNDRY_TOKEN and the supplied credential play no part in the selection.
func (r *Resolver) Logout(inputs config.Auth, all bool) ([]Identity, error) {
	s, err := r.store()
	if err != nil {
		return nil, err
	}
	entries, err := s.list()
	if err != nil {
		return nil, err
	}
	chosen := entries
	if !all {
		sel := newSelector(inputs)
		switch chosen = selectedEntries(entries, inputs); len(chosen) {
		case 0:
			return nil, fault.New(3, "no saved session for "+sel.String())
		case 1:
		default:
			return nil, fault.New(2, strconv.Itoa(len(chosen))+" saved sessions match; set FOUNDRY_KEY_ID and --foundry-url to choose one, or use --all")
		}
	}
	removed := make([]Identity, 0, len(chosen))
	for _, e := range chosen {
		if err = s.remove(e); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return removed, err
		}
		removed = append(removed, entryIdentity(e, r.now()))
	}
	return removed, nil
}
