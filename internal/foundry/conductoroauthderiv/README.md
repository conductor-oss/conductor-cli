# Conductor-derived authentication

This package contains the CLI side of the custom Conductor/Foundry authentication
protocol. It resembles OAuth 2.1 in its use of browser sign-in, bearer credentials,
and PKCE, but it is **not an OAuth 2.1 implementation**. The existing protocol must
remain compatible with Foundry's `conductor-oauth-deriv` module.

Use maintained, standard OAuth 2.1 libraries wherever their behavior fits this
protocol. Keep hand-written authentication code to the minimum needed for the
custom contract. This reduces the need for application developers to understand
and implement OAuth security details. For example, use `golang.org/x/oauth2` for
PKCE verifier generation and S256 challenges. Do not replace those helpers with
local cryptographic implementations, or force the custom exchange through a
standard grant API that changes its wire behavior.

## Boundary

This package owns browser approval and polling, approval
URL validation, and credential interpretation, including the existing requirement
that human sessions have a JWT expiry. Foundry verifies credentials; locally read
JWT claims are only display and expiry hints.

The `auth` package owns credential selection and session persistence. The `cli`
package owns browser launching and terminal output. The shared `foundry` client
owns HTTP details through named `StartCLILogin`, and `PollCLIToken`
operations, plus transport, redaction, and error handling; `foundryurl` catalogs routes.
Login sequencing and protocol interpretation stay here.

`ParseClaims` is a deliberate exception to library-based JWT handling: it reads
unverified display and expiry hints without validating headers or signatures.
Preserve its existing opaque-token and malformed-claim behavior. It must never
authenticate a credential or grant permissions. See `CONTRIBUTING.md` for this
exception and independent cryptographic test-vector guidance.

## Compatibility contract

- API keys are sent directly as bearer credentials; no credential exchange is performed.
- Human login sends a JSON `challenge` and receives `id`, `verificationUrl`, and
  `expiresIn`. Approval occurs in the browser, followed by JSON `verifier` polling.
- Pending approval is HTTP 202 with a null token. Polling is every two seconds,
  with a five-minute overall deadline. This is not the OAuth device grant.
- The browser's approved token is transferred unchanged. It can be an identity
  provider's ID token accepted by Conductor, rather than an OAuth access token.
- The CLI obtains the canonical identity from Foundry's authenticated user API.
  Human login does not provide a refresh token. API keys are rotated through Foundry.

Keep these differences here. A change to the protocol requires coordinated server
and CLI compatibility work, not a local attempt to make one side standard OAuth.
Retain tests for verifier binding, polling, destination checks, identity validation,
and credential redaction when replacing implementation details with libraries.
