package outbound

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"aphel/config"
	"aphel/module"
	"aphel/organization"
)

const (
	UserAgent    = "Aphel/1.0"
	LongestReply = 2048

	defaultContentType = "application/json"
	longestConnect     = 5 * time.Second
	keptIdle           = 90 * time.Second
	mostIdle           = 100
)

var (
	Methods         = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
	reservedHeaders = []string{"content-type", "user-agent", "content-length", "host", "connection", "transfer-encoding", "upgrade"}
)

type Policy struct {
	AllowPrivate bool
	RequireHTTPS bool
	Timeout      time.Duration
}

type PolicySource interface {
	Outbound(settings *organization.Config, base Policy) Policy
}

type Header struct{ Name, Value string }

type Request struct {
	URL         string
	Method      string
	Headers     []Header
	ContentType string
	Body        string
}

type Reply struct {
	Status   *int
	Body     *string
	Duration time.Duration
	Error    *string
}

func (r *Reply) Succeeded() bool {
	return r.Error == nil && r.Status != nil && *r.Status >= http.StatusOK && *r.Status < http.StatusMultipleChoices
}

func Reserved(header string) bool {
	return slices.Contains(reservedHeaders, strings.ToLower(strings.TrimSpace(header)))
}

func Current(ctx context.Context) (Policy, error) {
	settings, err := organization.Configuration(ctx)
	if err != nil {
		return Policy{}, err
	}
	sources, err := module.Extensions[PolicySource](ctx)
	base := config.OutboundFromEnvironment()
	policy := Policy{AllowPrivate: base.AllowPrivateNetworks, Timeout: base.Timeout}
	for _, source := range sources {
		policy = source.Outbound(settings, policy)
	}
	return policy, err
}

var clients sync.Map

func (p Policy) Client() *http.Client {
	if known, ok := clients.Load(p); ok {
		return known.(*http.Client)
	}
	known, _ := clients.LoadOrStore(p, p.newClient())
	return known.(*http.Client)
}

func (p Policy) newClient() *http.Client {
	connecting := min(p.Timeout, longestConnect)
	return &http.Client{
		Timeout:       p.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DialContext:         p.dial,
			TLSHandshakeTimeout: connecting,
			ForceAttemptHTTP2:   true,
			MaxIdleConns:        mostIdle,
			IdleConnTimeout:     keptIdle,
		},
	}
}

func (p Policy) ClientAs(identity tls.Certificate) *http.Client {
	client := p.newClient()
	transport := client.Transport.(*http.Transport)
	transport.TLSClientConfig, transport.DisableKeepAlives = &tls.Config{Certificates: []tls.Certificate{identity}}, true
	return client
}

type connectError struct{ cause error }

func (e *connectError) Error() string { return "could not connect to the endpoint" }

func (e *connectError) Unwrap() error { return e.cause }

func (p Policy) dial(ctx context.Context, network, address string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, min(p.Timeout, longestConnect))
	defer cancel()
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, &connectError{err}
	}
	addresses, err := p.resolve(ctx, host)
	if err != nil {
		return nil, &connectError{err}
	}
	var dialer net.Dialer
	for _, candidate := range addresses {
		var connection net.Conn
		if connection, err = dialer.DialContext(ctx, network, net.JoinHostPort(candidate.String(), port)); err == nil {
			return connection, nil
		}
	}
	return nil, &connectError{err}
}

func (p Policy) Send(ctx context.Context, sent Request) *Reply {
	started := time.Now()
	reply := &Reply{}
	if err := p.exchange(ctx, sent, reply); err != nil {
		message := err.Error()
		reply.Error = &message
	}
	reply.Duration = time.Since(started)
	return reply
}

func (p Policy) exchange(ctx context.Context, sent Request, reply *Reply) error {
	if err := p.Check(ctx, sent.URL); err != nil {
		return fmt.Errorf("URL not allowed: %w", err)
	}
	request, err := sent.build(ctx)
	if err != nil {
		return p.describe(err)
	}
	response, err := p.Client().Do(request)
	if err != nil {
		return p.describe(err)
	}
	defer response.Body.Close()
	reply.Status = &response.StatusCode
	content, _ := io.ReadAll(io.LimitReader(response.Body, LongestReply))
	if text := strings.TrimRight(strings.ToValidUTF8(string(content), "\uFFFD"), "\uFFFD"); text != "" {
		reply.Body = &text
	}
	return nil
}

func (s Request) build(ctx context.Context) (*http.Request, error) {
	carries := s.Method != http.MethodGet && s.Method != http.MethodDelete
	var body io.Reader
	if carries {
		body = strings.NewReader(s.Body)
	}
	request, err := http.NewRequestWithContext(ctx, s.Method, s.URL, body)
	if err != nil {
		return nil, err
	}
	for _, header := range s.Headers {
		if !Reserved(header.Name) {
			request.Header.Add(strings.TrimSpace(header.Name), header.Value)
		}
	}
	request.Header.Set("User-Agent", UserAgent)
	if carries {
		request.Header.Set("Content-Type", defaultContentType)
		if s.ContentType != "" {
			request.Header.Set("Content-Type", s.ContentType)
		}
	}
	return request, nil
}

func (p Policy) describe(err error) error {
	var waiting net.Error
	var connecting *connectError
	switch {
	case errors.As(err, &waiting) && waiting.Timeout():
		return fmt.Errorf("timed out after %d s", int(p.Timeout.Seconds()))
	case errors.As(err, &connecting):
		return connecting
	}
	for inner := errors.Unwrap(err); inner != nil; inner = errors.Unwrap(err) {
		err = inner
	}
	return fmt.Errorf("request failed: %w", err)
}
