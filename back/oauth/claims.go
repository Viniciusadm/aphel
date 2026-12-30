package oauth

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	"aphel/fault"
)

const clockSkew = 300

type Claims map[string]any

func invalidToken(message string) error {
	return fault.New(fault.Validation, CodeInvalidToken, message)
}

func DecodeClaims(token string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, invalidToken("the id token is malformed")
	}
	content, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	var claims Claims
	if err != nil || json.Unmarshal(content, &claims) != nil || claims == nil {
		return nil, invalidToken("the id token is malformed")
	}
	return claims, nil
}

func (c Claims) Text(key string) string {
	text, _ := c[key].(string)
	return strings.TrimSpace(text)
}

func (c Claims) Flag(key string) bool {
	switch value := c[key].(type) {
	case bool:
		return value
	case string:
		return strings.EqualFold(value, "true")
	}
	return false
}

func (c Claims) moment(key string) (int64, bool) {
	number, ok := c[key].(float64)
	return int64(number), ok && number == float64(int64(number))
}

func (c Claims) meantFor(client string) bool {
	switch audience := c["aud"].(type) {
	case string:
		return audience == client
	case []any:
		for _, one := range audience {
			if one == client {
				return true
			}
		}
	}
	return false
}

func (c Claims) Check(client, nonce string, now time.Time) error {
	if !c.meantFor(client) {
		return invalidToken("the id token was issued to another client")
	}
	if audiences, several := c["aud"].([]any); several && len(audiences) > 1 && c.Text("azp") != client {
		return invalidToken("the id token has an unexpected authorized party")
	}
	expires, ok := c.moment("exp")
	if !ok {
		return invalidToken("the id token has no expiration")
	}
	if expires+clockSkew < now.Unix() {
		return invalidToken("the id token expired")
	}
	if issued, ok := c.moment("iat"); ok && issued-clockSkew > now.Unix() {
		return invalidToken("the id token was issued in the future")
	}
	if c.Text("nonce") != nonce || nonce == "" {
		return invalidToken("the id token nonce does not match")
	}
	return nil
}
