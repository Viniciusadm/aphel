package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strings"

	"aphel/contracts/ai"
	"aphel/fault"
	"aphel/module"
	"aphel/text"
)

const (
	providerPoint = "ai.provider"
	pluginPrefix  = "plugin:"
)

var pluginName = regexp.MustCompile(`^[a-z0-9_]{1,80}$`)

type plugin struct{}

func validProtocol(written string) bool {
	name, plugged := strings.CutPrefix(written, pluginPrefix)
	return written == Anthropic || written == OpenAI || plugged && pluginName.MatchString(name)
}

func pluginFailure(output json.RawMessage) error {
	var answered struct {
		Error *struct {
			Code    string  `json:"code"`
			Message *string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(output, &answered) != nil || answered.Error == nil {
		return nil
	}
	message := "the AI provider plugin reported an error"
	if answered.Error.Message != nil {
		message = text.Cut(*answered.Error.Message, 300)
	}
	switch answered.Error.Code {
	case "auth_failed":
		return unavailable(codeCredentials, message)
	case "rate_limited":
		return fault.New(fault.RateLimited, codeTooMany, message)
	case "timeout":
		return unavailable(codeTimeout, message)
	case "refused":
		return refused()
	case "unsupported":
		return unavailable(codeUnsupported, message)
	}
	return unavailable(codeProvider, message)
}

func (e *endpoint) call(ctx context.Context, operation, subject string, value any) (json.RawMessage, error) {
	name := strings.TrimPrefix(e.protocol, pluginPrefix)
	offered, err := module.Contributions(ctx, providerPoint)
	if err != nil {
		return nil, err
	}
	input := map[string]any{"op": operation, "base_url": e.address, "api_key": nil, "model": e.model, "json_schema": e.structured, subject: value}
	if e.key != "" {
		input["api_key"] = e.key
	}
	for index := range offered {
		if offered[index].Name != name {
			continue
		}
		output, err := offered[index].Call(ctx, input)
		if err != nil {
			return nil, unavailable(codeProvider, "the AI provider plugin failed: "+err.Error())
		}
		return output, pluginFailure(output)
	}
	return nil, unavailable(codeProvider, "the AI provider plugin "+name+" is not installed or is turned off")
}

func (plugin) complete(ctx context.Context, at *endpoint, request *ai.Request) (*ai.Response, error) {
	output, err := at.call(ctx, "complete", "request", logged(request))
	if err != nil {
		return nil, err
	}
	response := &ai.Response{}
	if json.Unmarshal(output, response) != nil {
		return nil, unavailable(codeProvider, "the AI provider plugin sent an unreadable answer")
	}
	if string(response.Output) == "null" {
		response.Output = nil
	}
	return response, nil
}

func (plugin) embed(ctx context.Context, at *endpoint, texts []string) ([][]float32, ai.Usage, error) {
	var answered struct {
		Vectors [][]float32 `json:"vectors"`
		Usage   ai.Usage    `json:"usage"`
	}
	output, err := at.call(ctx, "embed", "texts", texts)
	if err != nil {
		return nil, ai.Usage{}, err
	}
	if json.Unmarshal(output, &answered) != nil || len(answered.Vectors) != len(texts) {
		return nil, ai.Usage{}, unavailable(codeEmpty, fewerVectors)
	}
	return answered.Vectors, answered.Usage, nil
}

func (plugin) transcribe(ctx context.Context, at *endpoint, audio *ai.Audio) (string, ai.Usage, error) {
	sent := map[string]any{"base64": base64.StdEncoding.EncodeToString(audio.Content), "mime_type": audio.Type, "file_name": audio.Name, "language": nil}
	if audio.Language != "" {
		sent["language"] = audio.Language
	}
	var answered struct {
		Text  string   `json:"text"`
		Usage ai.Usage `json:"usage"`
	}
	output, err := at.call(ctx, "transcribe", "audio", sent)
	if err == nil {
		_ = json.Unmarshal(output, &answered)
	}
	return answered.Text, answered.Usage, err
}
