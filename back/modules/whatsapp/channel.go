package whatsapp

import (
	"context"
	_ "embed"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"aphel/channels"
	"aphel/contracts/messaging"
	"aphel/contracts/party"
	"aphel/fault"
	"aphel/payload"
	"aphel/text"
)

const (
	accessToken = "access_token"
	appSecret   = "app_secret"
	verifyToken = "verify_token"

	numberKey  = "phone_number_id"
	accountKey = "business_account_id"
	shownKey   = "display_phone_number"

	longestNumber     = 32
	longestReference  = 64
	longestExternalID = 255
	longestAnswer     = 200

	codeChannelInvalid = "messaging_channel_invalid"
)

//go:embed locales/channel.json
var definition []byte

func newChannel() *messaging.Channel {
	channel := &messaging.Channel{
		ContactKind: party.Phone, Limits: messaging.FamilyLimits(messaging.WhatsApp),
		Check: check, Address: address, Test: test, Send: send, FetchMedia: fetchMedia,
		WebhookURL: channels.WebhookURL, VerifyWebhook: verify, ReadWebhook: read,
	}
	if err := json.Unmarshal(definition, &channel.Definition); err != nil {
		panic(err)
	}
	return channel
}

func written(config map[string]any, key string) string {
	value, _ := config[key].(string)
	return strings.TrimSpace(value)
}

func digits(value string, most int) bool {
	return value != "" && len(value) <= most && text.Digits(value) == value
}

func numberOf(config map[string]any) (string, error) {
	if number := written(config, numberKey); digits(number, longestNumber) {
		return number, nil
	}
	return "", messaging.Refused(codeChannelInvalid, "informe o ID numérico do número na Meta")
}

func check(config map[string]any) (map[string]any, fault.Problems) {
	var problems fault.Problems
	normalized := map[string]any{}
	for _, key := range []string{numberKey, accountKey, shownKey} {
		normalized[key] = nil
		if value := written(config, key); value != "" {
			normalized[key] = value
			if key != shownKey && !digits(value, longestNumber) {
				problems.Check("config."+key, "use só números")
			}
		}
	}
	if normalized[numberKey] == nil {
		problems.Check("config."+numberKey, "preencha este campo")
	}
	return normalized, problems
}

func address(config map[string]any) string {
	if shown := written(config, shownKey); shown != "" {
		return shown
	}
	return written(config, numberKey)
}

func test(ctx context.Context, connection *messaging.Connection) (string, error) {
	meta, err := connect(connection)
	if err != nil {
		return "", err
	}
	if account := written(connection.Config, accountKey); account != "" {
		if _, err := meta.ask(ctx, http.MethodPost, graphAddress+"/"+account+"/subscribed_apps", "", nil); err != nil {
			slog.WarnContext(ctx, "whatsapp app subscription failed", "account", account, "error", err)
		}
	}
	about, err := meta.ask(ctx, http.MethodGet, graphAddress+"/"+meta.number+"?fields=display_phone_number,verified_name", "", nil)
	if err != nil {
		return "", err
	}
	name, _ := textAt(about, "verified_name")
	shown, _ := textAt(about, shownKey)
	return text.Cut(strings.TrimSpace(strings.TrimSpace(name)+" "+strings.TrimSpace(shown)), longestAnswer), nil
}

func send(ctx context.Context, connection *messaging.Connection, message *messaging.Outgoing) (string, error) {
	meta, err := connect(connection)
	if err != nil {
		return "", err
	}
	to := text.Digits(message.To)
	if to == "" {
		return "", messaging.Refused(codeProvider, "a conversa não tem telefone")
	}
	composed, err := meta.compose(ctx, message)
	if err != nil {
		return "", err
	}
	composed["messaging_product"], composed["recipient_type"], composed["to"] = messaging.WhatsApp, "individual", to
	body, err := payload.Encode(composed)
	if err != nil {
		return "", err
	}
	answered, err := meta.ask(ctx, http.MethodPost, meta.address("messages"), "application/json", body)
	if err != nil {
		return "", err
	}
	if accepted := listAt(answered, "messages"); len(accepted) > 0 {
		if id, _ := textAt(accepted[0], "id"); id != "" {
			return text.Cut(id, longestExternalID), nil
		}
	}
	return "", messaging.Failed(codeProvider, "the provider did not return a message id")
}

func fetchMedia(ctx context.Context, connection *messaging.Connection, reference string) (*messaging.MediaFile, error) {
	if !digits(reference, longestReference) {
		return nil, messaging.Refused(codeMediaInvalid, "the media id is invalid")
	}
	meta, err := connect(connection)
	if err != nil {
		return nil, err
	}
	about, err := meta.ask(ctx, http.MethodGet, graphAddress+"/"+reference, "", nil)
	if err != nil {
		return nil, err
	}
	given, _ := textAt(about, "url")
	location, err := url.Parse(given)
	if err != nil || !ofMeta(location) {
		return nil, messaging.Failed(codeProvider, "the provider returned no media URL")
	}
	content, err := meta.exchange(ctx, http.MethodGet, given, "", nil)
	if err != nil {
		return nil, err
	}
	kind, told := textAt(about, "mime_type")
	if !told {
		kind = "application/octet-stream"
	}
	return &messaging.MediaFile{MimeType: kind, Bytes: content}, nil
}
