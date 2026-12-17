package conductoroauthderiv

import (
	"encoding/base64"
	"fmt"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func TestExpiryHintsAndExpiredNumericDates(t *testing.T) {
	for _, tc := range []struct {
		payload        string
		known, expired bool
	}{
		{`{"exp":0}`, true, true},
		{`{"exp":-1}`, true, true},
		{`{"exp":4102444800}`, true, false},
		{`{}`, false, false},
		{`{"exp":null}`, false, false},
		{`{"exp":"invalid"}`, false, false},
		{`invalid`, false, false},
	} {
		t.Run(tc.payload, func(t *testing.T) {
			token := "header." + base64.RawURLEncoding.EncodeToString([]byte(tc.payload)) + ".signature"
			expiry := Expiry(token)
			if got := !expiry.IsZero(); got != tc.known {
				t.Fatalf("known expiry=%t, want %t", got, tc.known)
			}
			if got := Expired(expiry, time.Unix(1800000000, 0)); got != tc.expired {
				t.Fatalf("expired=%t, want %t", got, tc.expired)
			}
		})
	}
	claims := ParseClaims("header." + base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"iss":%q,"sub":"app"}`, testutil.Foundry(t, urlutil.Origin(urlutil.HTTPS, testurl.ConductorHost).String()).UnversionedAPI().String()))) + ".signature")
	if claims.Issuer != testutil.Foundry(t, urlutil.Origin(urlutil.HTTPS, testurl.ConductorHost).String()).UnversionedAPI().String() || claims.Subject != "app" || !claims.Expiry.IsZero() {
		t.Fatalf("claims: %#v", claims)
	}
}

func TestTokenAlphabet(t *testing.T) {
	for _, token := range []string{"opaque", "a.b.c", "AZaz09-._~+/=="} {
		if err := ValidateToken(token); err != nil {
			t.Fatalf("rejected %q: %v", token, err)
		}
	}
	// Shell quote characters, including the Unicode quotes PowerShell accepts, never reach an export.
	for _, token := range []string{"", "secret\r\nheader", "a'b", `a"b`, "a’b", "a b", "a\\b", "a$b", "a;b"} {
		if err := ValidateToken(token); err == nil {
			t.Fatalf("accepted %q", token)
		}
	}
}

func TestExpiredUsesAnInclusiveBoundaryAndAllowsUnknownExpiry(t *testing.T) {
	now := time.Unix(1800000000, 0)
	for _, tc := range []struct {
		expiry time.Time
		want   bool
	}{
		{time.Time{}, false},
		{now.Add(-time.Nanosecond), true},
		{now, true},
		{now.Add(time.Nanosecond), false},
	} {
		if got := Expired(tc.expiry, now); got != tc.want {
			t.Errorf("Expired(%v) = %v, want %v", tc.expiry, got, tc.want)
		}
	}
}

func TestHumanTokenExpiryPreservesJWTRequirement(t *testing.T) {
	now := time.Unix(1800000000, 0)
	for _, tc := range []struct {
		name, token string
		valid       bool
	}{
		{"opaque", "opaque", false},
		{"missing expiry", "e30.e30.signature", false},
		{"expired", "e30." + base64.RawURLEncoding.EncodeToString([]byte(`{"exp":1800000000}`)) + ".signature", false},
		{"valid", "e30." + base64.RawURLEncoding.EncodeToString([]byte(`{"exp":1800000060}`)) + ".signature", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expiry, err := HumanTokenExpiry(tc.token, now)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
			if tc.valid && !expiry.Equal(now.Add(time.Minute)) {
				t.Fatalf("expiry: %v", expiry)
			}
		})
	}
}
