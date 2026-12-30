package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"aphel/fault"
	"aphel/version"
)

const (
	CodeProviderUnavailable = "provider_unavailable"
	CodeExchangeFailed      = "token_exchange_failed"
	CodeInvalidGrant        = "invalid_grant"
	CodeInvalidToken        = "invalid_token"

	wellKnown       = "/.well-known/openid-configuration"
	mostDocuments   = 256
	documentsLast   = time.Hour
	requestTimeout  = 15 * time.Second
	longestDocument = 8 << 20
)

type Endpoints struct {
	Issuer        string `json:"issuer"`
	Authorization string `json:"authorization_endpoint"`
	Token         string `json:"token_endpoint"`
}

type Credentials struct {
	ClientID     string
	ClientSecret string
}

type Parameter struct{ Name, Value string }

type Tokens struct {
	Access  string  `json:"access_token"`
	Refresh *string `json:"refresh_token"`
	ID      *string `json:"id_token"`
	Expires *int64  `json:"expires_in"`
}

type Authorization struct {
	ClientID    string
	RedirectURI string
	Scopes      []string
	State       string
	Nonce       string
	Verifier    string
	Extra       []Parameter
}

func RandomToken(size int) string {
	content := make([]byte, size)
	rand.Read(content)
	return base64.RawURLEncoding.EncodeToString(content)
}

func Hash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func EncodeParameters(parameters []Parameter) string {
	pairs := make([]string, len(parameters))
	for index, one := range parameters {
		pairs[index] = formEscape(one.Name) + "=" + formEscape(one.Value)
	}
	return strings.Join(pairs, "&")
}

func Segment(text string) string { return strings.ReplaceAll(url.QueryEscape(text), "+", "%20") }

func formEscape(text string) string {
	return strings.NewReplacer("~", "%7E", "%2A", "*").Replace(url.QueryEscape(text))
}

func (a Authorization) URL(endpoint string) string {
	parameters := append([]Parameter{
		{"response_type", "code"}, {"client_id", a.ClientID}, {"redirect_uri", a.RedirectURI}, {"scope", strings.Join(a.Scopes, " ")},
		{"state", a.State}, {"nonce", a.Nonce}, {"code_challenge", Challenge(a.Verifier)}, {"code_challenge_method", "S256"},
	}, a.Extra...)
	separator := "?"
	if strings.Contains(endpoint, "?") {
		separator = "&"
	}
	return endpoint + separator + EncodeParameters(parameters)
}

func DiscoveryURL(written string) (string, bool) {
	address := strings.TrimRight(strings.TrimSpace(written), "/")
	if !strings.HasPrefix(address, "https://") {
		return "", false
	}
	return strings.TrimSuffix(address, wellKnown) + wellKnown, true
}

var client = sync.OnceValue(func() *http.Client {
	return &http.Client{
		Timeout:       requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
})

func Do(request *http.Request) (status int, content []byte, err error) {
	request.Header.Set("User-Agent", "Aphel/"+version.Current)
	response, err := client().Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	content, err = io.ReadAll(io.LimitReader(response.Body, longestDocument))
	return response.StatusCode, content, err
}

func succeeded(status int) bool {
	return status >= http.StatusOK && status < http.StatusMultipleChoices
}

func unavailable(message string) error { return fault.New(fault.Configuration, "", message) }

func (e *Endpoints) Exchange(ctx context.Context, credentials Credentials, code, redirectURI, verifier string) (*Tokens, error) {
	return requestTokens(ctx, e.Token, []Parameter{
		{"grant_type", "authorization_code"}, {"code", code}, {"redirect_uri", redirectURI},
		{"client_id", credentials.ClientID}, {"client_secret", credentials.ClientSecret}, {"code_verifier", verifier},
	})
}

func (e *Endpoints) Refresh(ctx context.Context, credentials Credentials, token, scopes string) (*Tokens, error) {
	form := []Parameter{
		{"grant_type", "refresh_token"}, {"refresh_token", token},
		{"client_id", credentials.ClientID}, {"client_secret", credentials.ClientSecret},
	}
	if scopes != "" {
		form = append(form, Parameter{"scope", scopes})
	}
	return requestTokens(ctx, e.Token, form)
}

func requestTokens(ctx context.Context, endpoint string, form []Parameter) (*Tokens, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(EncodeParameters(form)))
	if err != nil {
		return nil, unavailable("the identity provider could not be reached")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	status, content, err := Do(request)
	if err != nil && status == 0 {
		return nil, unavailable("the identity provider could not be reached")
	}
	if err != nil {
		return nil, unavailable("the identity provider answered with an unreadable body")
	}
	if succeeded(status) {
		var tokens struct {
			Tokens
			Access *string `json:"access_token"`
		}
		if json.Unmarshal(content, &tokens) != nil || tokens.Access == nil {
			return nil, fault.New(fault.Validation, CodeExchangeFailed, "the identity provider answered without a token")
		}
		tokens.Tokens.Access = *tokens.Access
		return &tokens.Tokens, nil
	}
	var refused struct {
		Error string `json:"error"`
	}
	json.Unmarshal(content, &refused)
	slog.WarnContext(ctx, "oauth token request refused", "status", status, "provider_error", refused.Error)
	if refused.Error == CodeInvalidGrant {
		return nil, fault.New(fault.Validation, CodeInvalidGrant, "the authorization was revoked or expired")
	}
	return nil, fault.New(fault.Validation, CodeExchangeFailed, "the identity provider refused the token request")
}

func Discover(ctx context.Context, address string) (*Endpoints, error) {
	refused := unavailable("the identity provider discovery document is unavailable")
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, refused
	}
	request.Header.Set("Accept", "application/json")
	status, content, err := Do(request)
	if err != nil || !succeeded(status) {
		return nil, refused
	}
	var found Endpoints
	secure := func(address string) bool { return strings.HasPrefix(address, "https://") }
	if json.Unmarshal(content, &found) != nil || found.Issuer == "" || !secure(found.Authorization) || !secure(found.Token) {
		return nil, refused
	}
	return &found, nil
}

type document struct {
	found *Endpoints
	read  time.Time
}

type Documents struct {
	mutex sync.Mutex
	known map[string]document
}

func (d *Documents) Discover(ctx context.Context, address string) (*Endpoints, error) {
	d.mutex.Lock()
	kept, ok := d.known[address]
	d.mutex.Unlock()
	if ok && time.Since(kept.read) < documentsLast {
		return kept.found, nil
	}
	found, err := Discover(ctx, address)
	if err != nil {
		return nil, err
	}
	d.mutex.Lock()
	defer d.mutex.Unlock()
	if d.known == nil || len(d.known) > mostDocuments {
		d.known = map[string]document{}
	}
	d.known[address] = document{found, time.Now()}
	return found, nil
}
