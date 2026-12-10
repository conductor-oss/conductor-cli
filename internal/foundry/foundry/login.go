package foundry

import (
	"context"
	"net/http"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

// CLILogin is the pending browser approval returned by Foundry.
type CLILogin struct {
	ID              string `json:"id"`
	VerificationURL string `json:"verificationUrl"`
	ExpiresIn       int    `json:"expiresIn"`
}

type loginToken struct {
	Token string `json:"token"`
}

// StartCLILogin starts a verifier-bound browser approval.
func (c *Client) StartCLILogin(ctx context.Context, challenge string) (CLILogin, error) {
	var result CLILogin
	err := c.do(ctx, http.MethodPost, foundryurl.Paths().CLILogin(), nil, map[string]string{"challenge": challenge}, &result)
	return result, err
}

// PollCLIToken exchanges a verifier for the approved token. An empty token is pending.
func (c *Client) PollCLIToken(ctx context.Context, id, verifier string) (string, error) {
	var result loginToken
	err := c.do(ctx, http.MethodPost, foundryurl.Paths().CLIToken(id), nil, map[string]string{"verifier": verifier}, &result)
	return result.Token, err
}
