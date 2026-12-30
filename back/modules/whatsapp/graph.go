package whatsapp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"aphel/contracts/messaging"
	"aphel/payload"
	"aphel/text"
)

const (
	graphAddress = "https://graph.facebook.com/v21.0"
	largestMedia = 16 << 20
	callTime     = 30 * time.Second
	connectTime  = 10 * time.Second
	mostHops     = 3

	longestProblem = 300

	codeUnreachable  = "whatsapp_unreachable"
	codeProvider     = "whatsapp_provider_error"
	codeAccess       = "whatsapp_auth_failed"
	codeMediaInvalid = "messaging_media_invalid"
	codeMediaLarge   = "messaging_media_too_large"

	windowClosed  = 131047
	tokenRejected = 190
)

var (
	passing   = []int64{4, 80007, 130429, 131000, 131016, 131048, 131056, 133004}
	metaHosts = []string{"facebook.com", "fbsbx.com", "fbcdn.net", "whatsapp.net"}
)

var graphClient = &http.Client{
	Timeout:   callTime,
	Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: connectTime}).DialContext, TLSHandshakeTimeout: connectTime, ForceAttemptHTTP2: true},
	CheckRedirect: func(next *http.Request, previous []*http.Request) error {
		if len(previous) < mostHops && ofMeta(next.URL) {
			return nil
		}
		return http.ErrUseLastResponse
	},
}

func ofMeta(address *url.URL) bool {
	host := address.Hostname()
	return address.Scheme == "https" && slices.ContainsFunc(metaHosts, func(known string) bool {
		return host == known || strings.HasSuffix(host, "."+known)
	})
}

func at(value any, path ...string) any {
	for _, name := range path {
		members, _ := value.(map[string]any)
		value = members[name]
	}
	return value
}

func textAt(value any, path ...string) (string, bool) {
	written, ok := at(value, path...).(string)
	return written, ok
}

func listAt(value any, path ...string) []any {
	items, _ := at(value, path...).([]any)
	return items
}

func refusal(status int, answered any) error {
	code, _ := at(answered, "error", "code").(int64)
	message, told := textAt(answered, "error", "message")
	if !told {
		message = fmt.Sprintf("the provider answered %d", status)
	}
	message = text.Cut(strings.Join(strings.Fields(message), " "), longestProblem)
	switch {
	case code == windowClosed:
		return messaging.Refused(messaging.CodeWindowClosed, "more than 24 hours since the last customer message; WhatsApp only accepts template messages now")
	case code == tokenRejected || status == http.StatusUnauthorized:
		return messaging.Refused(codeAccess, "the access token was rejected by Meta")
	case slices.Contains(passing, code) || status >= http.StatusInternalServerError || status == http.StatusTooManyRequests:
		return messaging.Failed(codeProvider, message)
	}
	return messaging.Refused(codeProvider, message)
}

type graph struct{ number, token string }

func connect(connection *messaging.Connection) (*graph, error) {
	number, err := numberOf(connection.Config)
	if err != nil {
		return nil, err
	}
	token, err := connection.Credentials.Require(accessToken)
	return &graph{number, token}, err
}

func (g *graph) exchange(ctx context.Context, method, address, contentType string, body []byte) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, messaging.Failed(codeUnreachable, err.Error())
	}
	request.Header.Set("Authorization", "Bearer "+g.token)
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	response, err := graphClient.Do(request)
	if err != nil {
		return nil, messaging.Failed(codeUnreachable, err.Error())
	}
	defer response.Body.Close()
	received, err := io.ReadAll(io.LimitReader(response.Body, largestMedia+1))
	switch {
	case err != nil:
		return nil, messaging.Failed(codeUnreachable, err.Error())
	case len(received) > largestMedia:
		return nil, messaging.Refused(codeMediaLarge, "a mídia passa de 16 MB")
	case response.StatusCode < 200 || response.StatusCode > 299:
		var answered any
		if payload.Decode(received, &answered) != nil {
			answered = nil
		}
		return nil, refusal(response.StatusCode, answered)
	}
	return received, nil
}

func (g *graph) ask(ctx context.Context, method, address, contentType string, body []byte) (any, error) {
	received, err := g.exchange(ctx, method, address, contentType, body)
	if err != nil {
		return nil, err
	}
	var answered any
	if payload.Decode(received, &answered) != nil {
		return nil, messaging.Failed(codeProvider, "the provider answered with an invalid body")
	}
	return answered, nil
}

func (g *graph) address(path string) string { return graphAddress + "/" + g.number + "/" + path }
