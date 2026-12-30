package ai

import (
	"encoding/base64"
	"encoding/json"
	"strings"
)

type Role string

const (
	User      Role = "user"
	Assistant Role = "assistant"
)

func (Role) Choices() []string { return []string{"user", "assistant"} }

type ContentKind string

const (
	Text       ContentKind = "text"
	ToolUse    ContentKind = "tool_call"
	ToolResult ContentKind = "tool_result"
	File       ContentKind = "file"
)

var FileTypes = []string{"application/pdf", "image/png", "image/jpeg", "image/webp", "image/gif"}

type Content struct {
	Kind      ContentKind     `json:"type"`
	Text      string          `json:"text,default"`
	ID        string          `json:"id,default"`
	Name      *string         `json:"name"`
	Input     json.RawMessage `json:"input,default"`
	Answer    string          `json:"content,default"`
	Failed    bool            `json:"is_error,default"`
	MediaType string          `json:"media_type,default"`
	Data      string          `json:"data,default"`
}

func (c Content) MarshalJSON() ([]byte, error) {
	shown := map[string]any{"type": c.Kind}
	switch c.Kind {
	case Text:
		shown["text"] = c.Text
	case ToolUse:
		shown["id"], shown["name"], shown["input"] = c.ID, c.Name, c.Input
	case ToolResult:
		shown["id"], shown["content"], shown["is_error"] = c.ID, c.Answer, c.Failed
	case File:
		shown["media_type"], shown["name"], shown["data"] = c.MediaType, c.Name, c.Data
	}
	return json.Marshal(shown)
}

func FileContent(mediaType string, name *string, content []byte) Content {
	return Content{Kind: File, MediaType: mediaType, Name: name, Data: base64.StdEncoding.EncodeToString(content)}
}

func (c *Content) Image() bool { return c.Kind == File && strings.HasPrefix(c.MediaType, "image/") }

type Message struct {
	Role    Role      `json:"role"`
	Content []Content `json:"content"`
}

func Says(role Role, text string) Message {
	return Message{role, []Content{{Kind: Text, Text: text}}}
}

func (m *Message) HasFiles() bool {
	for index := range m.Content {
		if m.Content[index].Kind == File {
			return true
		}
	}
	return false
}

func (m *Message) Text() string {
	var written strings.Builder
	for _, content := range m.Content {
		if content.Kind == Text {
			written.WriteString(content.Text)
		}
	}
	return written.String()
}

type Tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Input       any    `json:"input_schema"`
}

type ToolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

type OutputSchema struct {
	Name   string `json:"name"`
	Schema any    `json:"schema"`
}

type Request struct {
	System      string        `json:"system"`
	Messages    []Message     `json:"messages"`
	MaxTokens   int           `json:"max_tokens"`
	Temperature *float32      `json:"temperature"`
	Tools       []Tool        `json:"tools"`
	Output      *OutputSchema `json:"output"`
}

type Stop string

const (
	Ended     Stop = "end"
	WantsTool Stop = "tool_use"
	CutShort  Stop = "max_tokens"
)

func (Stop) Choices() []string { return []string{"end", "tool_use", "max_tokens"} }

type Usage struct {
	InputTokens  *int64 `json:"input_tokens"`
	OutputTokens *int64 `json:"output_tokens"`
	AudioSeconds *int64 `json:"audio_seconds"`
}

type Response struct {
	Text      string          `json:"text"`
	ToolCalls []ToolCall      `json:"tool_calls"`
	Output    json.RawMessage `json:"output"`
	Stop      Stop            `json:"stop"`
	Usage     Usage           `json:"usage"`
}
