package guest

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"aphel/contracts/certificates"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/outbound"
	"aphel/secrets"

	"golang.org/x/net/http/httpguts"
)

const (
	codeHostNotAllowed      = "plugin_host_not_allowed"
	codeHTTPFailed          = "plugin_http_failed"
	codeIdentityUnavailable = "plugin_record_identity_unavailable"
	largestBody             = 16 << 20
	leastTime               = 100 * time.Millisecond
	longestExchange         = 60 * time.Second
	idempotencyHeader       = "idempotency-key"
)

var withheld = []string{"host", "content-length", "connection", "transfer-encoding", "proxy-authorization", "upgrade"}

func unreachable(format string, arguments ...any) error {
	return fault.Newf(fault.Unavailable, codeHTTPFailed, format, arguments...)
}

type sending struct {
	plugin  *catalog.Plugin
	direct  bool
	request *HTTPRequest
	address *url.URL
}

func fetch(ctx context.Context, plugin *catalog.Plugin, direct bool, request *HTTPRequest) (*HTTPResponse, error) {
	policy, err := outbound.Current(ctx)
	if err != nil {
		return nil, err
	}
	address, err := policy.Parse(request.URL)
	if err != nil {
		return nil, fault.New(fault.Validation, codeHostNotAllowed, "the URL is not allowed: "+err.Error())
	}
	if host := address.Hostname(); !plugin.Manifest.HostAllowed(host) && !plugin.Manifest.SettingHostAllowed(plugin.Settings, host) {
		return nil, fault.Newf(fault.Forbidden, codeHostNotAllowed, "the plugin %s did not declare %s in http.allowed_hosts", plugin.Key, host)
	}
	s := &sending{plugin, direct, request, address}
	client, err := s.client(ctx, outbound.Policy{AllowPrivate: policy.AllowPrivate, Timeout: longestExchange})
	if err != nil {
		return nil, err
	}
	if deadline, limited := ctx.Deadline(); limited && time.Until(deadline) < leastTime {
		return nil, unreachable("the plugin call has no time left for an HTTP request")
	}
	prepared, err := s.prepare(ctx)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(prepared)
	if err != nil {
		var known *url.Error
		if errors.As(err, &known) {
			err = known.Err
		}
		return nil, unreachable("the HTTP request failed: %s", err)
	}
	defer response.Body.Close()
	return receive(response)
}

func (s *sending) client(ctx context.Context, policy outbound.Policy) (*http.Client, error) {
	if s.request.ClientIdentity == nil {
		return policy.Client(), nil
	}
	pem, err := s.identity(ctx, *s.request.ClientIdentity)
	if err != nil {
		return nil, err
	}
	identity, err := ParseIdentity(pem)
	if err != nil {
		return nil, err
	}
	return policy.ClientAs(identity), nil
}

func ParseIdentity(pem string) (tls.Certificate, error) {
	identity, err := tls.X509KeyPair([]byte(pem), []byte(pem))
	if err != nil {
		err = invalid("invalid TLS identity: expected a PEM certificate chain and matching private key")
	}
	return identity, err
}

func (s *sending) identity(ctx context.Context, name string) (string, error) {
	if kind, id, ofRecord := certificates.ParseIdentity(name); ofRecord {
		return s.recordIdentity(ctx, kind, id)
	}
	setting, err := identitySetting(s.plugin.Manifest, name, s.address)
	if err != nil {
		return "", err
	}
	return configured(ctx, s.plugin.Key, setting, "client identity is not configured")
}

func configured(ctx context.Context, plugin string, setting *manifest.Setting, missing string) (string, error) {
	known, err := secrets.Reveal(ctx, SecretKey(plugin, setting))
	if err != nil {
		return "", err
	}
	if known == nil {
		return "", fault.New(fault.Configuration, "", missing)
	}
	return *known, nil
}

func (s *sending) recordIdentity(ctx context.Context, kind, id string) (string, error) {
	if err := originAllowed(s.address, s.plugin.Manifest.HTTP.CertificateOrigins); err != nil {
		return "", err
	}
	if !s.direct {
		return "", fault.New(fault.Forbidden, codeIdentityUnavailable, "a record certificate can only be used in a direct call, not in a deferred effect")
	}
	provider, err := identities(ctx)
	if err != nil {
		return "", err
	}
	return provider.Identity(ctx, kind, id, "mTLS "+origin(s.address)+" ("+s.plugin.Key+")")
}

func identities(ctx context.Context) (certificates.Identities, error) {
	return module.Require[certificates.Identities](ctx, codeIdentityUnavailable, "the certificates module is not enabled")
}

func (s *sending) prepare(ctx context.Context) (*http.Request, error) {
	method := strings.ToUpper(s.request.Method)
	if !httpguts.ValidHeaderFieldName(method) {
		return nil, invalid("the HTTP method is invalid")
	}
	var protected, credential string
	if s.request.Authentication != nil {
		setting, err := authenticationSetting(s.plugin.Manifest, *s.request.Authentication, s.address)
		if err != nil {
			return nil, err
		}
		stored, err := configured(ctx, s.plugin.Key, setting, "HTTP credential is not configured")
		if err != nil {
			return nil, err
		}
		if protected, credential, err = CredentialHeader(stored); err != nil {
			return nil, err
		}
	}
	var body io.Reader
	if s.request.Body != nil {
		if len(s.request.Body) > largestBody {
			return nil, invalid("the request body exceeds %d bytes", largestBody)
		}
		body = strings.NewReader(string(s.request.Body))
	}
	prepared, err := http.NewRequestWithContext(ctx, method, s.address.String(), body)
	if err != nil {
		return nil, invalid("the HTTP method is invalid")
	}
	prepared.Header.Set("Accept", "*/*")
	prepared.Header["User-Agent"] = []string{""}
	if err := s.headers(prepared.Header, protected); err != nil {
		return nil, err
	}
	if protected != "" {
		prepared.Header.Set(protected, credential)
	}
	return prepared, nil
}

func (s *sending) headers(target http.Header, protected string) error {
	given := map[string]bool{}
	for _, header := range s.request.Headers {
		name, content := strings.ToLower(header[0]), header[1]
		switch {
		case !httpguts.ValidHeaderFieldName(name):
			return invalid("the header name %s is invalid", header[0])
		case name == protected:
			return invalid("request headers cannot override a credential header")
		case slices.Contains(withheld, name):
			continue
		case !httpguts.ValidHeaderFieldValue(content):
			return invalid("the header %s has an invalid value", name)
		case !given[name]:
			target.Del(name)
		}
		given[name] = true
		target.Add(name, content)
	}
	return nil
}

func receive(response *http.Response) (*HTTPResponse, error) {
	content, err := io.ReadAll(io.LimitReader(response.Body, largestBody+1))
	if err != nil {
		return nil, unreachable("the HTTP response could not be read: %s", err)
	}
	if len(content) > largestBody {
		return nil, unreachable("the HTTP response exceeds %d bytes", largestBody)
	}
	received := &HTTPResponse{Status: response.StatusCode, Headers: []Pair{}, Body: content}
	for name, values := range response.Header {
		for _, text := range values {
			if !strings.ContainsFunc(text, func(letter rune) bool { return letter > unicode.MaxASCII }) {
				received.Headers = append(received.Headers, Pair{strings.ToLower(name), text})
			}
		}
	}
	slices.SortStableFunc(received.Headers, func(left, right Pair) int { return strings.Compare(left[0], right[0]) })
	return received, nil
}

func (c *call) httpFetch(ctx context.Context, request HTTPRequest) (*HTTPResponse, error) {
	return fetch(ctx, c.plugin, true, &request)
}

func origin(address *url.URL) string {
	host := strings.ToLower(address.Host)
	if address.Scheme == "https" {
		host = strings.TrimSuffix(host, ":443")
	}
	return address.Scheme + "://" + host
}

func originAllowed(address *url.URL, origins []string) error {
	if address.Scheme == "https" {
		for _, written := range origins {
			allowed, err := url.Parse(written)
			if err == nil && manifest.ValidOrigin(written) && origin(allowed) == origin(address) {
				return nil
			}
		}
	}
	return fault.New(fault.Forbidden, "plugin_tls_origin_not_allowed", "client identity is not allowed for this HTTPS origin")
}

func identitySetting(declared *manifest.Manifest, name string, address *url.URL) (*manifest.Setting, error) {
	setting := declared.Setting(name)
	if setting == nil || setting.Kind != manifest.TLSIdentity {
		return nil, fault.New(fault.Forbidden, "plugin_tls_identity_not_declared", "client identity is not declared")
	}
	return setting, originAllowed(address, setting.TLSOrigins)
}

func authenticationSetting(declared *manifest.Manifest, name string, address *url.URL) (*manifest.Setting, error) {
	setting := declared.Setting(name)
	if setting == nil || setting.Kind != manifest.HTTPCredential {
		return nil, fault.New(fault.Forbidden, "plugin_http_credential_not_declared", "HTTP credential is not declared")
	}
	return setting, originAllowed(address, setting.HTTPOrigins)
}

type credential struct {
	Scheme   string  `json:"scheme"`
	Token    *string `json:"token"`
	Username *string `json:"username"`
	Password *string `json:"password"`
	Name     *string `json:"name"`
	Value    *string `json:"value"`
}

func CredentialHeader(written string) (name, value string, err error) {
	var known credential
	refusal := invalid("invalid HTTP credential")
	decoder := json.NewDecoder(strings.NewReader(written))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&known) != nil {
		return "", "", refusal
	}
	bearer, basic, header := known.Token != nil, known.Username != nil && known.Password != nil, known.Name != nil && known.Value != nil
	switch {
	case known.Scheme == "bearer" && bearer && !basic && !header && *known.Token != "" && !strings.ContainsFunc(*known.Token, unicode.IsSpace):
		name, value = "authorization", "Bearer "+*known.Token
	case known.Scheme == "basic" && basic && !bearer && !header && *known.Username != "" && !strings.Contains(*known.Username, ":"):
		name, value = "authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(*known.Username+":"+*known.Password))
	case known.Scheme == "header" && header && !bearer && !basic && *known.Value != "":
		name, value = strings.ToLower(*known.Name), *known.Value
	default:
		return "", "", refusal
	}
	if !httpguts.ValidHeaderFieldName(name) || slices.Contains(withheld, name) || name == idempotencyHeader || !httpguts.ValidHeaderFieldValue(value) {
		return "", "", refusal
	}
	return name, value, nil
}
