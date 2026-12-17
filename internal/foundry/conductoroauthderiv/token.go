package conductoroauthderiv

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
)

// Claims are the unverified JWT claims the CLI reads for display and renewal.
// Foundry validates authentication; these are hints only.
type Claims struct {
	Issuer, Subject string
	Expiry          time.Time
}

// ParseClaims reads the payload of a JWT. Opaque tokens and JWTs without the
// claims yield zero values.
func ParseClaims(token string) Claims {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}
	}
	var raw struct {
		Issuer  string `json:"iss"`
		Subject string `json:"sub"`
		Exp     *int64 `json:"exp"`
	}
	if json.Unmarshal(payload, &raw) != nil {
		return Claims{}
	}
	claims := Claims{Issuer: raw.Issuer, Subject: raw.Subject}
	if raw.Exp != nil {
		claims.Expiry = time.Unix(*raw.Exp, 0).UTC()
	}
	return claims
}

// Expiry reads JWT exp as a renewal hint. Opaque tokens have no known expiry.
func Expiry(token string) time.Time { return ParseClaims(token).Expiry }

// tokenAlphabet is the RFC 6750 b64token character set. Restricting tokens to it
// keeps them safe in HTTP headers and in every supported shell export.
const tokenAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~+/="

// ValidateToken checks that a credential is safe for bearer headers and shell exports.
func ValidateToken(token string) error {
	if token == "" || strings.ContainsFunc(token, func(r rune) bool { return !strings.ContainsRune(tokenAlphabet, r) }) {
		return fault.New(5, "invalid authentication token")
	}
	return nil
}

// WellFormed reports bearer-token syntax only; it does not authenticate the token.
func WellFormed(token string) bool { return ValidateToken(token) == nil }

// Expired reports whether a known expiry has been reached. Unknown expiry is not expired.
func Expired(expiry, now time.Time) bool { return !expiry.IsZero() && !now.Before(expiry) }

// HumanTokenExpiry enforces the existing human-session JWT requirement.
func HumanTokenExpiry(token string, now time.Time) (time.Time, error) {
	if err := ValidateToken(token); err != nil {
		return time.Time{}, err
	}
	expiry := Expiry(token)
	if expiry.IsZero() || Expired(expiry, now) {
		return time.Time{}, fault.New(5, "Foundry returned an expired or invalid human JWT")
	}
	return expiry, nil
}
