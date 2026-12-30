package oauth

import (
	"encoding/base64"
	"testing"
	"time"
)

func TestClaimsAreChecked(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	valid := func() Claims { return Claims{"aud": "me", "exp": 1_000_100.0, "iat": 999_999.0, "nonce": "n"} }
	if err := valid().Check("me", "n", now); err != nil {
		t.Error(err)
	}
	for name, change := range map[string]func(Claims){
		"audience": func(c Claims) { c["aud"] = "x" }, "party": func(c Claims) { c["aud"] = []any{"me", "x"} }, "expired": func(c Claims) { c["exp"] = 1.0 },
		"no expiration": func(c Claims) { delete(c, "exp") }, "future": func(c Claims) { c["iat"] = 2_000_000.0 }, "nonce": func(c Claims) { c["nonce"] = "z" },
	} {
		claims := valid()
		if change(claims); claims.Check("me", "n", now) == nil {
			t.Error(name)
		}
	}
	token := "h." + base64.RawURLEncoding.EncodeToString([]byte(`{"email":" a "}`)) + ".s"
	if claims, err := DecodeClaims(token); err != nil || claims.Text("email") != "a" {
		t.Error(claims, err)
	}
}

func TestAuthorizationAddress(t *testing.T) {
	address := Authorization{ClientID: "c", RedirectURI: "https://a/b", Scopes: []string{"x", "y"}, State: "s", Nonce: "n", Verifier: "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"}.URL("https://p/auth?z=1")
	if address != "https://p/auth?z=1&response_type=code&client_id=c&redirect_uri=https%3A%2F%2Fa%2Fb&scope=x+y&state=s&nonce=n&code_challenge=E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM&code_challenge_method=S256" {
		t.Error(address)
	}
}
