package messaging

import (
	"encoding/json"
	"regexp"
)

type ContentKind string

const (
	TextContent     ContentKind = "text"
	MediaContent    ContentKind = "media"
	ButtonsContent  ContentKind = "buttons"
	ListContent     ContentKind = "list"
	TemplateContent ContentKind = "template"
)

func (ContentKind) Choices() []string {
	return []string{string(TextContent), string(MediaContent), string(ButtonsContent), string(ListContent), string(TemplateContent)}
}

type ChoiceOption struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Description *string `json:"description"`
}

type ChoiceSection struct {
	Title   *string        `json:"title"`
	Options []ChoiceOption `json:"options"`
}

type TemplateHeader struct {
	Kind     string  `json:"kind"`
	FileID   string  `json:"file_id"`
	Filename *string `json:"filename"`
}

type Content struct {
	Type       ContentKind     `json:"type"`
	Kind       string          `json:"kind,default"`
	FileID     string          `json:"file_id,default"`
	Filename   *string         `json:"filename"`
	Options    []ChoiceOption  `json:"options,default"`
	Button     string          `json:"button,default"`
	Sections   []ChoiceSection `json:"sections,default"`
	Name       string          `json:"name,default"`
	Language   string          `json:"language,default"`
	Parameters []string        `json:"parameters,default"`
	Header     *TemplateHeader `json:"header"`
}

var contentFields = map[ContentKind][]string{
	MediaContent: {"kind", "file_id"}, ButtonsContent: {"options"}, ListContent: {"button", "sections"}, TemplateContent: {"name", "language"},
}

func (c *Content) Missing(given func(string) bool) string {
	for _, name := range contentFields[c.Type] {
		if !given(name) {
			return name
		}
	}
	return ""
}

func (c Content) MarshalJSON() ([]byte, error) {
	shown := map[string]any{"type": c.Type}
	switch c.Type {
	case "":
		shown["type"] = TextContent
	case MediaContent:
		shown["kind"], shown["file_id"], shown["filename"] = c.Kind, c.FileID, c.Filename
	case ButtonsContent:
		shown["options"] = append([]ChoiceOption{}, c.Options...)
	case ListContent:
		shown["button"], shown["sections"] = c.Button, append([]ChoiceSection{}, c.Sections...)
	case TemplateContent:
		shown["name"], shown["language"], shown["parameters"] = c.Name, c.Language, append([]string{}, c.Parameters...)
		if c.Header != nil {
			shown["header"] = c.Header
		}
	}
	return json.Marshal(shown)
}

type Media struct {
	Kind     string  `json:"kind"`
	Filename string  `json:"filename"`
	MimeType string  `json:"mime_type"`
	Bytes    []byte  `json:"bytes"`
	URL      *string `json:"url"`
}

type Outgoing struct {
	To         string   `json:"to"`
	ToName     *string  `json:"to_name"`
	Body       string   `json:"body"`
	Subject    *string  `json:"subject"`
	MessageID  string   `json:"message_id"`
	InReplyTo  *string  `json:"in_reply_to"`
	References []string `json:"references"`
	Content    Content  `json:"content"`
	Media      *Media   `json:"media"`
}

type Attachment struct {
	Kind     string  `json:"kind"`
	MimeType *string `json:"mime_type"`
	Filename *string `json:"filename"`
	FileID   *string `json:"file_id"`
	MediaRef *string `json:"media_ref"`
}

type HTML struct {
	Content  string
	Designed bool
}

type Inbound struct {
	ExternalID  string       `json:"external_id"`
	From        string       `json:"from"`
	FromName    *string      `json:"from_name"`
	Subject     *string      `json:"subject"`
	Body        string       `json:"body"`
	Type        string       `json:"message_type"`
	InReplyTo   *string      `json:"in_reply_to"`
	References  []string     `json:"references,default"`
	SentAt      *int64       `json:"sent_at"`
	Attachments []Attachment `json:"attachments,default"`
	OptionID    *string      `json:"option_id"`
	HTML        *HTML        `json:"-"`
}

type StatusUpdate struct {
	ExternalID string  `json:"external_id"`
	Status     string  `json:"status"`
	At         *int64  `json:"at"`
	Error      *string `json:"error"`
}

const BulkMessage = "bulk_email"

func Automatic(messageType string) bool {
	return messageType == "auto_reply" || messageType == "bounce"
}

var kindShape = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)

func ValidKind(kind string) bool { return kindShape.MatchString(kind) }
