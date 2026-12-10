package conductoroauthderiv

import (
	"context"
	"net"
	"regexp"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"golang.org/x/oauth2"
)

var approvalID = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// HumanLogin completes a verifier-bound login after the user approves it in Foundry.
func HumanLogin(ctx context.Context, endpoint string, timeouts foundry.Timeouts, show func(string, string) error) (string, string, error) {
	c, err := foundry.NewWithRetry(endpoint, "", timeouts, 0)
	if err != nil {
		return "", "", err
	}
	defer c.CloseIdleConnections()
	base := c.Endpoints()
	origin := base.Root()
	if origin.Scheme != "https" && origin.Hostname() != "localhost" && !net.ParseIP(origin.Hostname()).IsLoopback() {
		return "", "", fault.New(2, "SSO login requires HTTPS except on loopback")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	verifier := oauth2.GenerateVerifier()
	start, err := c.StartCLILogin(ctx, oauth2.S256ChallengeFromVerifier(verifier))
	if err != nil {
		return "", "", err
	}
	if !validApproval(base, start.VerificationURL, start.ID) {
		return "", "", fault.New(1, "Foundry returned an invalid login destination")
	}
	if err = show(start.VerificationURL, start.ID[:8]); err != nil {
		return "", "", err
	}
	return awaitHumanLogin(ctx, c, start.ID, verifier)
}

func validApproval(base foundryurl.Endpoints, destination, id string) bool {
	return approvalID.MatchString(id) && destination == base.LoginApproval(id).String()
}

func awaitHumanLogin(ctx context.Context, c *foundry.Client, id, verifier string) (string, string, error) {
	for {
		token, err := c.PollCLIToken(ctx, id, verifier)
		if err != nil {
			return "", "", err
		}
		if token != "" {
			c = c.WithToken(token)
			identity, identityErr := c.CurrentUser(ctx)
			if identityErr != nil {
				return "", "", identityErr
			}
			if identity.Kind != "USER" {
				return "", "", fault.New(1, "Foundry did not return a human identity")
			}
			return token, identity.ID, nil
		}
		if err = foundry.Pause(ctx, 2*time.Second); err != nil {
			return "", "", err
		}
	}
}
