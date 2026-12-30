package messaging

import (
	"encoding/json"
	"time"

	"aphel/change"
	"aphel/channels"
	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/payload"
)

type state string

const (
	open     state = "open"
	pending  state = "pending"
	resolved state = "resolved"
)

func (state) Choices() []string { return []string{string(open), string(pending), string(resolved)} }

const (
	inbound  = "in"
	outbound = "out"

	received = "received"
	queued   = "queued"
	sent     = "sent"
	failed   = "failed"

	statusPending = "pending"
	statusActive  = "active"
	statusError   = "error"
)

type Notices struct {
	Enabled  bool    `json:"enabled"`
	Template *string `json:"template_name"`
	Language *string `json:"template_language"`
}

type channel struct {
	id         string
	kind       string
	name       string
	config     map[string]any
	active     bool
	status     string
	lastError  *string
	checkedAt  *clock.Moment
	polledAt   *clock.Moment
	fetched    messaging.FetchState
	actingUser *string
	notices    Notices
	createdBy  string
	createdAt  time.Time
	updatedAt  time.Time

	compiled *messaging.Channel
	enabled  *messaging.Channel
}

func (c *channel) provider() (*messaging.Channel, error) {
	if c.enabled == nil {
		return nil, channels.Unavailable(c.kind)
	}
	return c.enabled, nil
}

func (c *channel) address() string {
	if c.compiled == nil {
		return ""
	}
	return c.compiled.Address(c.config)
}

func (c *channel) threaded() bool { return c.compiled != nil && c.compiled.References }

func (c *channel) window() *messaging.Window {
	if c.compiled == nil {
		return nil
	}
	return c.compiled.Window()
}

func (c *channel) replyUntil(found *conversation) *time.Time {
	window := c.window()
	if window == nil || found == nil || found.lastInboundAt == nil {
		return nil
	}
	until := found.lastInboundAt.Add(time.Duration(window.Seconds) * time.Second)
	return &until
}

type reference struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Kind    string `json:"kind"`
}

func (c *channel) reference() reference { return reference{c.id, c.name, c.address(), c.kind} }

type conversation struct {
	id            string
	channelID     string
	peer          string
	peerName      *string
	subject       *string
	links         []change.Ref
	status        state
	assignee      *string
	handler       *string
	unread        int
	lastMessageAt time.Time
	lastInboundAt *clock.Moment
	preview       *string
	direction     *string
	createdAt     time.Time
}

type message struct {
	id             string
	conversationID string
	channelID      string
	direction      string
	externalID     *string
	sender         string
	senderName     *string
	subject        *string
	body           string
	kind           string
	content        json.RawMessage
	optionID       *string
	status         string
	errorCode      *string
	errorMessage   *string
	inReplyTo      *string
	references     *string
	sentBy         *string
	sentByService  *string
	providerAt     *clock.Moment
	sentAt         *clock.Moment
	deliveredAt    *clock.Moment
	readAt         *clock.Moment
	designed       *bool
	createdAt      time.Time
}

type attachment struct {
	id               string
	messageID        string
	kind             string
	mimeType         *string
	filename         *string
	size             *int64
	fileID           *string
	mediaRef         *string
	status           string
	problem          *string
	transcript       *string
	transcriptStatus *string
	createdAt        time.Time
}

type LinkedRecord struct {
	RecordType string  `json:"record_type"`
	ID         string  `json:"id"`
	Title      *string `json:"title"`
	Accessible bool    `json:"accessible"`
}

type ConversationChannel struct {
	Available      bool   `json:"available"`
	UsesReferences bool   `json:"uses_references"`
	MaxBody        int    `json:"max_body_chars"`
	Window         *int64 `json:"reply_window_seconds"`
	ID             string `json:"id"`
	Name           string `json:"name"`
	Kind           string `json:"kind"`
	Address        string `json:"address"`
	Active         bool   `json:"is_active"`
}

type Summary struct {
	ID            string              `json:"id"`
	Channel       ConversationChannel `json:"channel"`
	Peer          string              `json:"peer"`
	PeerName      *string             `json:"peer_name"`
	Subject       *string             `json:"subject"`
	Status        state               `json:"status"`
	Assignee      *string             `json:"assignee_user_id"`
	Handler       *string             `json:"handler"`
	Unread        int                 `json:"unread_count"`
	LastMessageAt clock.Moment        `json:"last_message_at"`
	Preview       *string             `json:"last_message_preview"`
	Direction     *string             `json:"last_message_direction"`
	Links         []LinkedRecord      `json:"links"`
	WindowEndsAt  *clock.Moment       `json:"reply_window_ends_at"`
	CreatedAt     clock.Moment        `json:"created_at"`
}

type AttachmentItem struct {
	ID               string  `json:"id"`
	Kind             string  `json:"kind"`
	MimeType         *string `json:"mime_type"`
	Filename         *string `json:"filename"`
	Size             *int64  `json:"size"`
	Status           string  `json:"status"`
	Downloadable     bool    `json:"downloadable"`
	Transcript       *string `json:"transcript"`
	TranscriptStatus *string `json:"transcript_status"`
}

type MessageItem struct {
	ID            string           `json:"id"`
	Direction     string           `json:"direction"`
	Sender        string           `json:"sender"`
	SenderName    *string          `json:"sender_name"`
	Subject       *string          `json:"subject"`
	Body          string           `json:"body"`
	QuoteLine     *int             `json:"quote_line"`
	HTML          *string          `json:"html"`
	Type          string           `json:"message_type"`
	Status        string           `json:"status"`
	ErrorCode     *string          `json:"error_code"`
	ErrorMessage  *string          `json:"error_message"`
	SentBy        *string          `json:"sent_by_user_id"`
	SentByService *string          `json:"sent_by_service"`
	ProviderAt    *clock.Moment    `json:"provider_timestamp"`
	SentAt        *clock.Moment    `json:"sent_at"`
	DeliveredAt   *clock.Moment    `json:"delivered_at"`
	ReadAt        *clock.Moment    `json:"read_at"`
	CreatedAt     clock.Moment     `json:"created_at"`
	OptionID      *string          `json:"option_id"`
	Content       json.RawMessage  `json:"content"`
	Attachments   []AttachmentItem `json:"attachments"`
}

type TransferInfo struct {
	ReceivedIn reference    `json:"received_in"`
	Reason     *string      `json:"reason"`
	MovedBy    *string      `json:"moved_by"`
	MovedAt    clock.Moment `json:"moved_at"`
}

type Detail struct {
	Conversation  *Summary      `json:"conversation"`
	Messages      []MessageItem `json:"messages"`
	TotalMessages int           `json:"total_messages"`
	Transfer      *TransferInfo `json:"transfer"`
}

type ReplyRequest struct {
	Body    string             `json:"body,default"`
	Content *messaging.Content `json:"content"`
}

func (r *ReplyRequest) content() messaging.Content {
	if r.Content == nil {
		return messaging.Content{Type: messaging.TextContent}
	}
	return *r.Content
}

type AssignRequest struct {
	UserID *payload.UUID `json:"user_id"`
}

type StatusRequest struct {
	Status state `json:"status"`
}

type LinkTarget struct {
	RecordType string       `json:"record_type"`
	RecordID   payload.UUID `json:"record_id"`
}

type LinkRequest struct {
	_     payload.Strict
	Links []LinkTarget `json:"links"`
}

func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func textOr(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

func same(left, right *string) bool {
	return left == right || left != nil && right != nil && *left == *right
}

func moment(at *time.Time) *clock.Moment {
	if at == nil {
		return nil
	}
	return &clock.Moment{Time: *at}
}
