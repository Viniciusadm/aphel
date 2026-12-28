package gateway

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"math"
	"mime"
	"mime/multipart"
	"net/textproto"
	"slices"
	"strings"

	"aphel/contracts/ai"
	"aphel/fault"
	"aphel/payload"
)

const (
	thoughtStart = "<think>"
	thoughtEnd   = "</think>"
	fewerVectors = "the AI provider returned fewer embeddings than texts"
)

type openAI struct{}

type openAIAnswer struct {
	Choices []struct {
		Finish  string `json:"finish_reason"`
		Message struct {
			Content any `json:"content"`
			Calls   []struct {
				ID       *string `json:"id"`
				Function struct {
					Name      *string `json:"name"`
					Arguments string  `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		Input  *float64 `json:"prompt_tokens"`
		Output *float64 `json:"completion_tokens"`
	} `json:"usage"`
}

func (e *endpoint) bearer() map[string]string {
	if e.key == "" {
		return nil
	}
	return map[string]string{"Authorization": "Bearer " + e.key}
}

func openAIFile(content *ai.Content) map[string]any {
	address := "data:" + content.MediaType + ";base64," + content.Data
	if content.Image() {
		return map[string]any{"type": "image_url", "image_url": map[string]any{"url": address}}
	}
	name := "document.pdf"
	if content.Name != nil {
		name = *content.Name
	}
	return map[string]any{"type": "file", "file": map[string]any{"filename": name, "file_data": address}}
}

func openAIMessage(message *ai.Message) []any {
	var calls, results, files []any
	for index := range message.Content {
		content := &message.Content[index]
		switch content.Kind {
		case ai.ToolUse:
			calls = append(calls, map[string]any{"id": content.ID, "type": "function", "function": map[string]any{"name": content.Name, "arguments": sortedJSON(content.Input)}})
		case ai.ToolResult:
			results = append(results, map[string]any{"role": "tool", "tool_call_id": content.ID, "content": content.Answer})
		case ai.File:
			files = append(files, openAIFile(content))
		}
	}
	if results != nil {
		return results
	}
	written := message.Text()
	entry := map[string]any{"role": message.Role, "content": written}
	if files != nil {
		if written != "" {
			files = slices.Insert(files, 0, any(map[string]any{"type": "text", "text": written}))
		}
		entry["content"] = files
	}
	if calls != nil {
		entry["tool_calls"] = calls
	}
	return []any{entry}
}

func sortedJSON(written json.RawMessage) string {
	var value any
	if payload.Decode(written, &value) == nil {
		if encoded, err := payload.Encode(value); err == nil {
			return string(encoded)
		}
	}
	return cmp.Or(string(written), "null")
}

func openAIBody(at *endpoint, request *ai.Request) (map[string]any, error) {
	system := request.System
	body := map[string]any{"model": at.model, "max_tokens": request.MaxTokens}
	if request.Temperature != nil {
		body["temperature"] = *request.Temperature
	}
	var tools []any
	for _, tool := range request.Tools {
		tools = append(tools, map[string]any{"type": "function", "function": map[string]any{"name": tool.Name, "description": tool.Description, "parameters": tool.Input}})
	}
	if tools != nil {
		body["tools"] = tools
	}
	switch {
	case request.Output != nil && at.structured:
		body["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": request.Output.Name, "schema": request.Output.Schema}}
	case request.Output != nil:
		schema, err := payload.Encode(request.Output.Schema)
		if err != nil {
			return nil, err
		}
		body["response_format"] = map[string]any{"type": "json_object"}
		system += "\n\nAnswer only with a JSON object that follows this JSON Schema:\n" + string(schema)
	}
	messages := []any{map[string]any{"role": "system", "content": system}}
	for index := range request.Messages {
		messages = append(messages, openAIMessage(&request.Messages[index])...)
	}
	body["messages"] = messages
	return body, nil
}

func withoutThoughts(written string) string {
	trimmed := strings.TrimLeft(written, " \t\r\n")
	if !strings.HasPrefix(trimmed, thoughtStart) {
		return written
	}
	if _, after, ended := strings.Cut(trimmed, thoughtEnd); ended {
		return strings.TrimLeft(after, " \t\r\n")
	}
	return written
}

func (openAI) complete(ctx context.Context, at *endpoint, request *ai.Request) (*ai.Response, error) {
	body, err := openAIBody(at, request)
	if err != nil {
		return nil, err
	}
	answered, err := ask[openAIAnswer](ctx, at.base()+"/chat/completions", body, at.bearer())
	if err != nil {
		return nil, err
	}
	response := &ai.Response{ToolCalls: []ai.ToolCall{}, Stop: ai.Ended, Usage: ai.Usage{InputTokens: tokens(answered.Usage.Input), OutputTokens: tokens(answered.Usage.Output)}}
	if len(answered.Choices) == 0 {
		return response, nil
	}
	choice := answered.Choices[0]
	if choice.Finish == "content_filter" {
		return nil, refused()
	}
	written, _ := choice.Message.Content.(string)
	response.Text = withoutThoughts(written)
	for _, call := range choice.Message.Calls {
		if call.ID == nil || call.Function.Name == nil {
			continue
		}
		input := json.RawMessage(call.Function.Arguments)
		if !json.Valid(input) {
			input = json.RawMessage("null")
		}
		response.ToolCalls = append(response.ToolCalls, ai.ToolCall{ID: *call.ID, Name: *call.Function.Name, Input: input})
	}
	if request.Output != nil {
		response.Output = ObjectIn(response.Text)
	}
	switch {
	case choice.Finish == "tool_calls" && len(response.ToolCalls) > 0:
		response.Stop = ai.WantsTool
	case choice.Finish == "length":
		response.Stop = ai.CutShort
	}
	return response, nil
}

func (openAI) embed(ctx context.Context, at *endpoint, texts []string) ([][]float32, ai.Usage, error) {
	type row struct {
		Index  int       `json:"index"`
		Vector []float32 `json:"embedding"`
	}
	answered, err := ask[struct {
		Data  []row `json:"data"`
		Usage struct {
			Input *float64 `json:"prompt_tokens"`
		} `json:"usage"`
	}](ctx, at.base()+"/embeddings", map[string]any{"model": at.model, "input": texts}, at.bearer())
	if err != nil {
		return nil, ai.Usage{}, err
	}
	rows := slices.DeleteFunc(answered.Data, func(found row) bool { return found.Vector == nil })
	if len(rows) != len(texts) {
		return nil, ai.Usage{}, unavailable(codeEmpty, fewerVectors)
	}
	slices.SortStableFunc(rows, func(left, right row) int { return cmp.Compare(left.Index, right.Index) })
	vectors := make([][]float32, len(rows))
	for index := range rows {
		vectors[index] = rows[index].Vector
	}
	return vectors, ai.Usage{InputTokens: tokens(answered.Usage.Input)}, nil
}

func audioForm(at *endpoint, audio *ai.Audio) ([]byte, string, error) {
	if _, _, err := mime.ParseMediaType(audio.Type); err != nil {
		return nil, "", fault.New(fault.Validation, "", "unsupported audio type")
	}
	var written bytes.Buffer
	form := multipart.NewWriter(&written)
	fields := [][2]string{{"model", at.model}, {"response_format", "json"}}
	if audio.Language != "" {
		fields = append(fields, [2]string{"language", audio.Language})
	}
	for _, field := range fields {
		if err := form.WriteField(field[0], field[1]); err != nil {
			return nil, "", err
		}
	}
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": audio.Name}))
	header.Set("Content-Type", audio.Type)
	part, err := form.CreatePart(header)
	if err == nil {
		_, err = part.Write(audio.Content)
	}
	if err == nil {
		err = form.Close()
	}
	return written.Bytes(), form.FormDataContentType(), err
}

func (openAI) transcribe(ctx context.Context, at *endpoint, audio *ai.Audio) (string, ai.Usage, error) {
	form, kind, err := audioForm(at, audio)
	if err != nil {
		return "", ai.Usage{}, err
	}
	received, err := post(ctx, at.base()+"/audio/transcriptions", kind, form, at.bearer())
	if err != nil {
		return "", ai.Usage{}, settled(err)
	}
	var answered struct {
		Text     string   `json:"text"`
		Duration *float64 `json:"duration"`
		Usage    struct {
			Input  *float64 `json:"input_tokens"`
			Output *float64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := readAnswer(received, &answered); err != nil {
		return "", ai.Usage{}, err
	}
	usage := ai.Usage{InputTokens: tokens(answered.Usage.Input), OutputTokens: tokens(answered.Usage.Output)}
	if answered.Duration != nil {
		seconds := int64(math.Ceil(max(*answered.Duration, 0)))
		usage.AudioSeconds = &seconds
	}
	return answered.Text, usage, nil
}
