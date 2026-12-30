package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"aphel/contracts/ai"
	"aphel/fault"
	"aphel/payload"
	"aphel/text"
)

const (
	codeProvider    = "ai_provider_error"
	codeCredentials = "ai_provider_auth_failed"
	codeTooMany     = "ai_provider_rate_limited"
	codeTimeout     = "ai_provider_timeout"
	codeRefused     = "ai_refused"
	codeEmpty       = "ai_empty_response"
	codeUnsupported = "ai_capability_unsupported"
	CodeInvalid     = "ai_invalid_response"

	Anthropic = "anthropic"
	OpenAI    = "openai_compatible"

	answerTime  = 2 * time.Minute
	connectTime = 10 * time.Second
	largest     = 64 << 20
)

var sharedClient = &http.Client{Timeout: answerTime, Transport: &http.Transport{
	Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: connectTime}).DialContext, TLSHandshakeTimeout: connectTime,
	ForceAttemptHTTP2: true, MaxIdleConnsPerHost: 8, IdleConnTimeout: 90 * time.Second,
}}

type endpoint struct {
	protocol   string
	address    string
	key        string
	model      string
	structured bool
}

type protocol interface {
	complete(ctx context.Context, at *endpoint, request *ai.Request) (*ai.Response, error)
	embed(ctx context.Context, at *endpoint, texts []string) ([][]float32, ai.Usage, error)
	transcribe(ctx context.Context, at *endpoint, audio *ai.Audio) (string, ai.Usage, error)
}

func (e *endpoint) speaks() protocol {
	switch e.protocol {
	case Anthropic:
		return anthropic{}
	case OpenAI:
		return openAI{}
	}
	return plugin{}
}

func unavailable(code, message string) *fault.Error {
	return fault.New(fault.Unavailable, code, message)
}

func refused() error {
	return fault.New(fault.Validation, codeRefused, "the AI model declined this request")
}

func retryable(err error) bool {
	for _, code := range []string{codeProvider, codeTimeout, codeTooMany, codeCredentials, codeUnsupported} {
		if fault.Is(err, code) {
			return true
		}
	}
	return false
}

func (e *endpoint) complete(ctx context.Context, request *ai.Request) (*ai.Response, error) {
	answer, err := e.speaks().complete(ctx, e, request)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(answer.Text) == "" && len(answer.ToolCalls) == 0 && answer.Output == nil {
		return nil, unavailable(codeEmpty, "the AI provider returned an empty answer")
	}
	return answer, nil
}

type rejection struct {
	status int
	detail string
}

func (r *rejection) Error() string { return r.failure().Error() }

func (r *rejection) failure() error {
	switch r.status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return unavailable(codeCredentials, "the AI provider rejected the configured credentials")
	case http.StatusTooManyRequests:
		return fault.New(fault.RateLimited, codeTooMany, "the AI provider is rate limiting this organization, try again later")
	}
	message := fmt.Sprintf("the AI provider answered HTTP %d", r.status)
	if r.detail != "" {
		message += ": " + r.detail
	}
	return unavailable(codeProvider, message)
}

func detailOf(content []byte) string {
	var answered map[string]any
	if json.Unmarshal(content, &answered) != nil {
		return ""
	}
	written, found := answered["error"].(string)
	if known, nested := answered["error"].(map[string]any); nested {
		written, found = known["message"].(string)
	}
	if !found {
		written, _ = answered["message"].(string)
	}
	if strings.TrimSpace(written) == "" {
		return ""
	}
	return text.Cut(written, 200)
}

func post(ctx context.Context, address, kind string, content []byte, headers map[string]string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(content))
	if err != nil {
		return nil, unavailable(codeProvider, "could not reach the AI provider")
	}
	request.Header.Set("Content-Type", kind)
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := sharedClient.Do(request)
	if err != nil {
		return nil, unreachable(err)
	}
	defer response.Body.Close()
	answered, err := io.ReadAll(io.LimitReader(response.Body, largest))
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, &rejection{response.StatusCode, detailOf(answered)}
	}
	if err != nil {
		return nil, unavailable(codeProvider, "the AI provider sent an unreadable answer")
	}
	return answered, nil
}

func unreachable(err error) error {
	var slow net.Error
	if errors.As(err, &slow) && slow.Timeout() {
		return unavailable(codeTimeout, "the AI provider did not answer in time")
	}
	return unavailable(codeProvider, "could not reach the AI provider")
}

func settled(err error) error {
	var rejected *rejection
	if errors.As(err, &rejected) {
		return rejected.failure()
	}
	return err
}

func dislikesTemperature(err error) bool {
	var rejected *rejection
	return errors.As(err, &rejected) && rejected.status == http.StatusBadRequest && strings.Contains(strings.ToLower(rejected.detail), "temperature")
}

func ask[T any](ctx context.Context, address string, body map[string]any, headers map[string]string) (answered T, err error) {
	for {
		content, err := payload.Encode(body)
		if err != nil {
			return answered, err
		}
		received, err := post(ctx, address, "application/json", content, headers)
		if _, warm := body["temperature"]; warm && dislikesTemperature(err) {
			delete(body, "temperature")
			continue
		}
		if err != nil {
			return answered, settled(err)
		}
		return answered, readAnswer(received, &answered)
	}
}

func readAnswer(received []byte, target any) error {
	if json.Unmarshal(received, target) != nil {
		return unavailable(codeProvider, "the AI provider sent an unreadable answer")
	}
	return nil
}

func ObjectIn(written string) json.RawMessage {
	start, end := strings.IndexByte(written, '{'), strings.LastIndexByte(written, '}')
	if start < 0 || end < start {
		return nil
	}
	if object := json.RawMessage(written[start : end+1]); json.Valid(object) {
		return object
	}
	return nil
}

func tokens(count *float64) *int64 {
	if count == nil || *count < 0 || *count != float64(uint32(*count)) {
		return nil
	}
	whole := int64(*count)
	return &whole
}
