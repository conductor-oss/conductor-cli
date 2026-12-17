package auth

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/conductoroauthderiv"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

// Identity sources, in resolution order.
const (
	SourceEnvironment = "environment" // FOUNDRY_TOKEN
	SourceSession     = "session"     // A saved session file
	SourceNone        = "none"        // Requests carry no credentials
)

// Identity statuses.
const (
	StatusValid   = "valid"
	StatusPending = "pending" // No credential supplied
	StatusExpired = "expired"
	StatusInvalid = "invalid"
	StatusNone    = "none"
)

// Identity describes the credentials an invocation uses, without the secret or token.
type Identity struct {
	Access    *foundry.CurrentUser `json:"access,omitempty"`
	Source    string               `json:"source"`
	Issuer    string               `json:"issuer,omitempty"`
	KeyID     string               `json:"keyId,omitempty"`
	Subject   string               `json:"subject,omitempty"`
	ExpiresAt *time.Time           `json:"expiresAt,omitempty"`
	Status    string               `json:"status"`
	Renewable bool                 `json:"renewalAvailable"`
	File      string               `json:"-"`
	Problem   string               `json:"problem,omitempty"`
}

type LogoutResult struct {
	Removed []Identity `json:"removed"`
}

// Session supplies one bearer credential and protects concurrent invalidation.
type Session struct {
	mu            sync.Mutex
	source        string
	issuer, keyID string
	foundryURL    string
	bindEndpoint  bool
	token         string
	expiry        time.Time
	now           func() time.Time
	// store persists explicitly saved credentials.
	store *store
	file  string
	// problem permanently prevents authentication, for example a rejected token.
	problem error
	// label and advice word the errors for a token that can no longer be used.
	label, advice string
}

func (s *Session) String() string   { return "session [REDACTED]" }
func (s *Session) GoString() string { return s.String() }

// Token returns a supplied credential until expiry or server rejection.
func (s *Session) Token(_ context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.problem != nil {
		return "", s.problem
	}
	if conductoroauthderiv.Expired(s.expiry, s.now()) {
		return "", fault.New(5, s.label+" has expired; "+s.advice)
	}
	return s.token, nil
}

// Invalidate removes rejected credentials without replaying the request.
func (s *Session) Invalidate(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if token == "" || token != s.token {
		return
	}
	if s.store != nil {
		s.store.removeToken(s.issuer, s.keyID, token)
		s.file = ""
	}
	s.problem = fault.New(5, s.label+" was rejected by Foundry; "+s.advice)
}

// Identity reports the current state without the token.
func (s *Session) Identity() Identity {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := Identity{Source: s.source, Issuer: s.issuer, KeyID: s.keyID, Renewable: false, File: s.file, Status: s.status()}
	if s.token != "" {
		claims := conductoroauthderiv.ParseClaims(s.token)
		id.Subject = claims.Subject
		if id.Issuer == "" {
			id.Issuer = claims.Issuer
		}
	}
	if subject, human := strings.CutPrefix(s.keyID, "human:"); human {
		id.KeyID, id.Subject = "", subject
	}
	if !s.expiry.IsZero() {
		expiry := s.expiry
		id.ExpiresAt = &expiry
	}
	if s.problem != nil {
		id.Problem = s.problem.Error()
	}
	return id
}

func (s *Session) status() string {
	switch {
	case s.problem != nil:
		return StatusInvalid
	case s.source == SourceNone:
		return StatusNone
	case s.token == "":
		return StatusPending
	case conductoroauthderiv.Expired(s.expiry, s.now()):
		return StatusExpired
	}
	return StatusValid
}

// adopt installs the credential and its optional expiry.
func (s *Session) adopt(token string, expiry time.Time) { s.token, s.expiry = token, expiry }

// Inspect asks Foundry for current access; token claims never determine authorization.
func (s *Session) Inspect(ctx context.Context, timeouts foundry.Timeouts) (Identity, error) {
	if _, err := s.Token(ctx); err != nil {
		return s.Identity(), err
	}
	if s.source == SourceNone {
		return s.Identity(), nil
	}
	if s.foundryURL == "" {
		return s.Identity(), fault.New(2, "Set --foundry-url or FOUNDRY_URL to verify access")
	}
	client, err := foundry.NewWithTokenSource(s.foundryURL, s, timeouts, foundry.DefaultRetry)
	if err != nil {
		return s.Identity(), err
	}
	defer client.CloseIdleConnections()
	access, err := client.CurrentUser(ctx)
	id := s.Identity()
	if err == nil {
		id.Access = &access
		id.Subject = access.ID
	}
	return id, err
}
