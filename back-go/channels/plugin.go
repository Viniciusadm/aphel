package channels

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"aphel/contracts/messaging"
	"aphel/contracts/party"
	"aphel/fault"
	"aphel/module"
	"aphel/organization"
	"aphel/payload"
	"aphel/text"
)

const (
	codePluginFailed = "messaging_plugin_failed"

	longestCode     = 64
	longestProblem  = 300
	longestDetail   = 200
	longestExternal = 255
)

func trimSlashes(address string) string { return strings.TrimRight(address, "/") }

type plugged struct {
	definition   messaging.Definition
	contribution *module.Contribution
}

func fromPlugin(ctx context.Context, contribution *module.Contribution) *messaging.Channel {
	var members map[string]any
	if err := json.Unmarshal(contribution.Data, &members); err != nil {
		members = map[string]any{}
	}
	members["key"] = contribution.Name
	for name, empty := range map[string]any{"fields": []any{}, "secrets": []any{}, "defaults": map[string]any{}, "label": map[string]any{}} {
		if _, written := members[name]; !written {
			members[name] = empty
		}
	}
	plugin := &plugged{contribution: contribution}
	content, err := json.Marshal(members)
	if err == nil {
		err = payload.DecodeValues(content, &plugin.definition, "messaging channel")
	}
	if err != nil {
		slog.WarnContext(ctx, "ignoring an invalid messaging channel contribution", "name", contribution.Name, "error", err)
		return nil
	}
	return plugin.channel()
}

func (p *plugged) channel() *messaging.Channel {
	channel := &messaging.Channel{
		Definition: p.definition, ContactKind: party.Phone, Limits: p.limits(), Source: p.contribution.Source,
		Check: p.check, Address: p.address, Test: p.test, Send: p.send, FetchMedia: p.fetchMedia, WebhookURL: p.webhookURL,
	}
	if kind := p.definition.ContactKind; kind != nil && (*kind == string(party.Email) || *kind == string(party.Web)) {
		channel.ContactKind = party.PointKind(*kind)
	}
	channel.References = channel.ContactKind == party.Email
	return channel
}

func (p *plugged) limits() *messaging.Limits {
	if rules := p.definition.Rules; rules != nil {
		return &messaging.Limits{
			MaxBody: rules.MaxBody, MaxButtons: rules.MaxButtons, MaxButtonTitle: rules.MaxButtonTitle,
			MaxListOptions: rules.MaxListOptions, Media: rules.Media,
		}
	}
	if p.definition.Family == nil {
		return nil
	}
	limits := messaging.FamilyLimits(*p.definition.Family)
	if seconds := p.definition.ReplyWindow; limits != nil && seconds != nil {
		if *seconds <= 0 {
			limits.Window = nil
		} else {
			limits.Window.Seconds = *seconds
		}
	}
	return limits
}

func textOf(config map[string]any, key string) string {
	written, _ := config[key].(string)
	return strings.TrimSpace(written)
}

func (p *plugged) check(config map[string]any) (map[string]any, fault.Problems) {
	normalized := make(map[string]any, len(p.definition.Fields))
	var problems fault.Problems
	for _, known := range p.definition.Fields {
		value := cmp.Or(textOf(config, known.Key), p.definition.Defaults[known.Key])
		if value == "" {
			normalized[known.Key] = nil
			if known.Required {
				problems.Check("config."+known.Key, "preencha este campo")
			}
			continue
		}
		normalized[known.Key] = value
		if len(known.Options) > 0 && !slices.ContainsFunc(known.Options, func(option messaging.Option) bool { return option.Value == value }) {
			problems.Check("config."+known.Key, "escolha uma das opções")
		}
	}
	return normalized, problems
}

func (p *plugged) address(config map[string]any) string {
	for _, known := range p.definition.Fields {
		if value := textOf(config, known.Key); value != "" {
			return value
		}
	}
	return ""
}

func (p *plugged) webhookURL(baseURL, channelID string) string {
	if p.definition.WebhookPath == nil || p.contribution.Source == "" {
		return ""
	}
	path := strings.ReplaceAll(strings.TrimLeft(*p.definition.WebhookPath, "/"), "{channel_id}", channelID)
	return baseURL + "/api/v1/public/p/" + p.contribution.Source + "/" + path
}

type answer struct {
	Error *struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		Permanent bool   `json:"permanent"`
	} `json:"error"`
	Detail     string  `json:"detail"`
	ExternalID string  `json:"external_id"`
	Content    string  `json:"base64"`
	MimeType   string  `json:"mime_type"`
	Filename   *string `json:"filename"`
}

func (p *plugged) call(ctx context.Context, operation string, connection *messaging.Connection, more map[string]any) (*answer, error) {
	config, err := organization.Configuration(ctx)
	if err != nil {
		return nil, err
	}
	input := map[string]any{"op": operation, "channel_id": connection.ChannelID, "webhook_url": nil, "config": connection.Config, "credentials": connection.Credentials}
	if address := p.webhookURL(trimSlashes(config.BaseURL()), connection.ChannelID); address != "" {
		input["webhook_url"] = address
	}
	for name, value := range more {
		input[name] = value
	}
	output, err := p.contribution.Call(ctx, input)
	if err != nil {
		return nil, messaging.Failed(codePluginFailed, "the channel plugin failed: "+err.Error())
	}
	var given answer
	var mismatched *json.UnmarshalTypeError
	if err := json.Unmarshal(output, &given); err != nil && !errors.As(err, &mismatched) {
		return nil, messaging.Failed(codePluginFailed, "the channel plugin failed: "+err.Error())
	}
	if given.Error == nil {
		return &given, nil
	}
	failure := messaging.Failure{Code: given.Error.Code, Permanent: given.Error.Permanent}
	if failure.Code == "" || len(failure.Code) > longestCode {
		failure.Code = codePluginFailed
	}
	failure.Message = text.Cut(cmp.Or(given.Error.Message, "the channel plugin reported an error"), longestProblem)
	return nil, &failure
}

func (p *plugged) test(ctx context.Context, connection *messaging.Connection) (string, error) {
	given, err := p.call(ctx, "test", connection, nil)
	if err != nil {
		return "", err
	}
	return text.Cut(given.Detail, longestDetail), nil
}

func (p *plugged) send(ctx context.Context, connection *messaging.Connection, message *messaging.Outgoing) (string, error) {
	sent := *message
	if sent.Media != nil && sent.Media.URL != nil {
		media := *sent.Media
		media.Bytes = []byte{}
		sent.Media = &media
	}
	given, err := p.call(ctx, "send", connection, map[string]any{"message": sent})
	if err != nil {
		return "", err
	}
	if given.ExternalID == "" {
		return "", messaging.Failed(codePluginFailed, "the channel plugin returned no message id")
	}
	return text.Cut(given.ExternalID, longestExternal), nil
}

func (p *plugged) fetchMedia(ctx context.Context, connection *messaging.Connection, ref string) (*messaging.MediaFile, error) {
	given, err := p.call(ctx, "fetch_media", connection, map[string]any{"media_ref": ref})
	if err != nil {
		return nil, err
	}
	content, err := base64.StdEncoding.DecodeString(given.Content)
	if err != nil || given.Content == "" {
		return nil, messaging.Failed(codePluginFailed, "the channel plugin returned no media")
	}
	return &messaging.MediaFile{MimeType: cmp.Or(given.MimeType, "application/octet-stream"), Filename: given.Filename, Bytes: content}, nil
}
