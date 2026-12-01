package auth

import (
	"context"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/logging"
)

// Explicit selectors win. Otherwise the most recently explicitly selected
// session for this endpoint is its default. Unassociated endpoints never guess.
func selectedEntries(entries []Entry, in config.Auth) []Entry {
	sel := newSelector(in)
	matches := usable(entries, sel)
	if sel.keyID != "" || in.FoundryURL == "" {
		return matches
	}
	endpoint := foundry.NormalizeEndpoint(in.FoundryURL)
	var selected []Entry
	var latest time.Time
	for _, e := range matches {
		stamp, ok := e.FoundryURLs[endpoint]
		if !ok {
			continue
		}
		if stamp.After(latest) {
			selected = nil
			latest = stamp
		}
		if stamp.Equal(latest) {
			selected = append(selected, e)
		}
	}
	return selected
}

// Authenticated is called only after a successful Foundry response. A failed
// request must not change the default account for an endpoint.
func (s *Session) Authenticated(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.bindEndpoint {
		return
	}
	if err := s.bind(); err != nil {
		logging.Component(ctx, "auth").WarnContext(ctx, "could not remember endpoint association", "error", err)
		return
	}
	s.bindEndpoint = false
}

func (s *Session) bind() error {
	if s.store == nil || s.foundryURL == "" || s.token == "" {
		return nil
	}
	endpoints := s.store.lookup(s.issuer, s.keyID).FoundryURLs
	if endpoints == nil {
		endpoints = map[string]time.Time{}
	}
	endpoints[foundry.NormalizeEndpoint(s.foundryURL)] = s.now()
	file, err := s.store.write(record{Version: recordVersion, Issuer: s.issuer, KeyID: s.keyID, Token: s.token, FoundryURLs: endpoints})
	if err == nil {
		s.file = file
	}
	return err
}

func selectionDescription(in config.Auth) string {
	sel := newSelector(in)
	if sel.empty() && in.FoundryURL != "" {
		return "Foundry endpoint " + foundry.NormalizeEndpoint(in.FoundryURL)
	}
	return sel.String()
}
