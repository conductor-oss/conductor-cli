package auth

import (
	"context"

	"github.com/conductor-oss/conductor-cli/internal/foundry/conductoroauthderiv"
	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

// HumanLogin saves a human session bound to the Foundry endpoint and canonical account.
func (r *Resolver) HumanLogin(ctx context.Context, inputs config.Auth, timeouts foundry.Timeouts, persist bool, show func(string, string) error) (*Session, error) {
	if inputs.FoundryURL == "" {
		return nil, fault.New(2, "SSO login requires a non-blank --foundry-url or FOUNDRY_URL")
	}
	if inputs.KeyID != "" {
		return nil, fault.New(2, "conductor deployments sso login cannot select a saved API key; unset FOUNDRY_KEY_ID and omit --key-id")
	}
	token, subject, err := conductoroauthderiv.HumanLogin(ctx, inputs.FoundryURL, timeouts, show)
	if err != nil {
		return nil, err
	}
	expiry, err := conductoroauthderiv.HumanTokenExpiry(token, r.now())
	if err != nil {
		return nil, err
	}
	session := r.request(inputs, !persist).session(SourceSession, foundry.NormalizeEndpoint(inputs.FoundryURL), "human:"+subject)
	session.label, session.advice = "human session", "run conductor deployments sso login"
	session.adopt(token, expiry)
	if persist {
		session.store, err = r.store()
		if err != nil {
			return nil, err
		}
		if err = session.bind(); err != nil {
			return nil, err
		}
	}
	return session, nil
}
