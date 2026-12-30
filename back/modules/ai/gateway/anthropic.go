package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"strings"

	"aphel/contracts/ai"
)

const (
	anthropicVersion = "2023-06-01"
	answerTool       = "respond"
)

type anthropic struct{}

type anthropicAnswer struct {
	Stop    string `json:"stop_reason"`
	Content []struct {
		Type  string          `json:"type"`
		Text  string          `json:"text"`
		ID    string          `json:"id"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	} `json:"content"`
	Usage struct {
		Input  *float64 `json:"input_tokens"`
		Output *float64 `json:"output_tokens"`
	} `json:"usage"`
}

func anthropicContent(content *ai.Content) map[string]any {
	switch content.Kind {
	case ai.ToolUse:
		return map[string]any{"type": "tool_use", "id": content.ID, "name": content.Name, "input": content.Input}
	case ai.ToolResult:
		return map[string]any{"type": "tool_result", "tool_use_id": content.ID, "content": content.Answer, "is_error": content.Failed}
	case ai.File:
		kind := "document"
		if content.Image() {
			kind = "image"
		}
		return map[string]any{"type": kind, "source": map[string]any{"type": "base64", "media_type": content.MediaType, "data": content.Data}}
	}
	return map[string]any{"type": "text", "text": content.Text}
}

func anthropicBody(at *endpoint, request *ai.Request) map[string]any {
	messages := make([]any, len(request.Messages))
	for index := range request.Messages {
		message := &request.Messages[index]
		content := make([]any, len(message.Content))
		for part := range message.Content {
			content[part] = anthropicContent(&message.Content[part])
		}
		messages[index] = map[string]any{"role": message.Role, "content": content}
	}
	body := map[string]any{"model": at.model, "max_tokens": request.MaxTokens, "system": request.System, "messages": messages}
	var tools []any
	for _, tool := range request.Tools {
		tools = append(tools, map[string]any{"name": tool.Name, "description": tool.Description, "input_schema": tool.Input})
	}
	if request.Output != nil {
		body["system"] = request.System + "\n\nGive the final answer only by calling the " + answerTool + " tool."
		tools = append(tools, map[string]any{"name": answerTool, "description": "Give the final answer (" + request.Output.Name + ")", "input_schema": request.Output.Schema})
	}
	if tools != nil {
		body["tools"] = tools
	}
	return body
}

func (anthropic) complete(ctx context.Context, at *endpoint, request *ai.Request) (*ai.Response, error) {
	address := at.base()
	if !strings.HasSuffix(address, "/v1") {
		address += "/v1"
	}
	answered, err := ask[anthropicAnswer](ctx, address+"/messages", anthropicBody(at, request), map[string]string{"x-api-key": at.key, "anthropic-version": anthropicVersion})
	if err != nil {
		return nil, err
	}
	if answered.Stop == "refusal" {
		return nil, refused()
	}
	response := &ai.Response{ToolCalls: []ai.ToolCall{}, Stop: ai.Ended, Usage: ai.Usage{InputTokens: tokens(answered.Usage.Input), OutputTokens: tokens(answered.Usage.Output)}}
	for _, block := range answered.Content {
		input := json.RawMessage(cmp.Or(string(block.Input), "null"))
		switch {
		case block.Type == "text":
			response.Text += block.Text
		case block.Type != "tool_use":
		case request.Output != nil && block.Name == answerTool:
			response.Output = input
		default:
			response.ToolCalls = append(response.ToolCalls, ai.ToolCall{ID: block.ID, Name: block.Name, Input: input})
		}
	}
	if request.Output != nil && response.Output == nil {
		response.Output = ObjectIn(response.Text)
	}
	switch {
	case answered.Stop == "tool_use" && len(response.ToolCalls) > 0:
		response.Stop = ai.WantsTool
	case answered.Stop == "max_tokens":
		response.Stop = ai.CutShort
	}
	return response, nil
}

func (anthropic) embed(context.Context, *endpoint, []string) ([][]float32, ai.Usage, error) {
	return nil, ai.Usage{}, unavailable(codeUnsupported, "this provider does not offer embeddings; route the embedding tier to an OpenAI-compatible provider")
}

func (anthropic) transcribe(context.Context, *endpoint, *ai.Audio) (string, ai.Usage, error) {
	return "", ai.Usage{}, unavailable(codeUnsupported, "this provider does not transcribe audio; route the transcription tier to an OpenAI-compatible provider")
}

func (e *endpoint) base() string { return strings.TrimRight(e.address, "/") }
