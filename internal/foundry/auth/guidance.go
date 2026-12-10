package auth

import (
	"net/http"
	"strings"
)

const loginHint = "Run conductor deployments sso login, or use conductor deployments login --token TOKEN with a credential from Foundry’s API keys page. FOUNDRY_TOKEN is also supported. Set --foundry-url or FOUNDRY_URL to select the endpoint. See conductor deployments login --help for setup."

// AuthenticationHint describes recovery for the credentials actually selected.
// Foundry calls this only after an authentication/authorization HTTP failure.
func (s *Session) AuthenticationHint(status int) string {
	source := s.Identity().Source
	if source == SourceNone {
		return "No authentication credentials are configured. " + loginHint
	}
	if status == http.StatusForbidden {
		return "Access was denied. Run conductor deployments identity show to check the selected account, and ask a Foundry tenant admin to check your tenant assignment and workspace grants (VIEWER for reads, EDITOR for changes)."
	}
	if source == SourceEnvironment {
		return "Foundry rejected FOUNDRY_TOKEN. Replace it, or unset it to use a saved session. Run conductor deployments identity show to check the selected identity; see conductor deployments login --help."
	}
	if strings.HasPrefix(s.keyID, "human:") {
		return "Foundry rejected the human session. Run conductor deployments sso login --foundry-url " + s.foundryURL + " to sign in again."
	}
	return "Foundry rejected the selected session. Run conductor deployments login to authenticate again, then conductor deployments identity show to check the account. See conductor deployments login --help for the required credentials."
}
