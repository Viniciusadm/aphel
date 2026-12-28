package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"

	"aphel/fault"
	"aphel/payload"
)

const (
	telegramAddress = "https://api.telegram.org"
	codeUnreachable = "assistant_telegram_unreachable"
	codeRefused     = "assistant_telegram_refused"
	largestAudio    = 20 << 20
	largestAnswer   = 4 << 20
	callTime        = 30 * time.Second
	connectTime     = 10 * time.Second
)

var telegramClient = &http.Client{
	Timeout:       callTime,
	Transport:     &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: connectTime}).DialContext, TLSHandshakeTimeout: connectTime, ForceAttemptHTTP2: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type telegram struct{ address, token string }

type button struct {
	Title string `json:"text"`
	Data  string `json:"callback_data"`
}

func unreachable(message string) error {
	return fault.New(fault.Unavailable, codeUnreachable, message)
}

func (t telegram) call(ctx context.Context, method string, body map[string]any) (any, error) {
	content, err := payload.Encode(body)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, t.address+"/bot"+t.token+"/"+method, bytes.NewReader(content))
	if err != nil {
		return nil, unreachable("Telegram did not answer")
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := telegramClient.Do(request)
	if err != nil {
		return nil, unreachable("Telegram did not answer")
	}
	defer response.Body.Close()
	received, err := io.ReadAll(io.LimitReader(response.Body, largestAnswer))
	var written any
	if err != nil || payload.Decode(received, &written) != nil {
		return nil, unreachable("Telegram sent an unreadable answer")
	}
	answer := mapIn(written)
	if answer["ok"] == true {
		return answer["result"], nil
	}
	description, told := answer["description"].(string)
	if !told {
		description = "request refused"
	}
	if response.StatusCode >= http.StatusInternalServerError || response.StatusCode == http.StatusTooManyRequests {
		return nil, unreachable(description)
	}
	return nil, fault.New(fault.Validation, codeRefused, description)
}

func (t telegram) me(ctx context.Context) (*connectedBot, error) {
	answered, err := t.call(ctx, "getMe", map[string]any{})
	if err != nil {
		return nil, err
	}
	about := mapIn(answered)
	return &connectedBot{ID: asText(about["id"]), Username: asText(about["username"]), Name: asText(about["first_name"])}, nil
}

func (t telegram) setWebhook(ctx context.Context, address, secret string) error {
	_, err := t.call(ctx, "setWebhook", map[string]any{
		"url": address, "secret_token": secret, "allowed_updates": []string{"message", "callback_query"}, "drop_pending_updates": true,
	})
	return err
}

func (t telegram) send(ctx context.Context, chat, text string, buttons ...button) error {
	body := map[string]any{"chat_id": chat, "text": text}
	if len(buttons) > 0 {
		body["reply_markup"] = map[string]any{"inline_keyboard": [][]button{buttons}}
	}
	_, err := t.call(ctx, "sendMessage", body)
	return err
}

func (t telegram) hint(ctx context.Context, method string, body map[string]any) {
	if _, err := t.call(ctx, method, body); err != nil {
		slog.DebugContext(ctx, "Telegram refused a hint", "method", method, "error", err)
	}
}

func (t telegram) typing(ctx context.Context, chat string) {
	t.hint(ctx, "sendChatAction", map[string]any{"chat_id": chat, "action": "typing"})
}

func (t telegram) acknowledge(ctx context.Context, chat string, pressed *callback) {
	t.hint(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": pressed.id})
	if pressed.message != nil {
		t.hint(ctx, "editMessageReplyMarkup", map[string]any{"chat_id": chat, "message_id": *pressed.message, "reply_markup": map[string]any{"inline_keyboard": []any{}}})
	}
}

func (t telegram) download(ctx context.Context, file string) ([]byte, error) {
	answered, err := t.call(ctx, "getFile", map[string]any{"file_id": file})
	if err != nil {
		return nil, err
	}
	path, _ := mapIn(answered)["file_path"].(string)
	if path == "" {
		return nil, fault.New(fault.Validation, codeRefused, "Telegram did not give the file")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, t.address+"/file/bot"+t.token+"/"+path, nil)
	if err != nil {
		return nil, unreachable("Telegram did not answer")
	}
	response, err := telegramClient.Do(request)
	if err != nil {
		return nil, unreachable("Telegram did not answer")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, unreachable("Telegram did not send the file")
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, largestAudio+1))
	if err != nil {
		return nil, unreachable("Telegram did not send the file")
	}
	if len(content) > largestAudio {
		return nil, fault.New(fault.Validation, codeRefused, "the file is too large")
	}
	return content, nil
}

func mapIn(value any) map[string]any {
	found, _ := value.(map[string]any)
	return found
}

func asText(value any) string {
	switch value := value.(type) {
	case nil:
		return ""
	case string:
		return value
	}
	written, _ := json.Marshal(value)
	return string(written)
}
