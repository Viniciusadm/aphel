package email

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"aphel/change"
	"aphel/database"
	"aphel/module"
	"aphel/payload"
)

const (
	EventReceived       = "email.received"
	EventOpened         = "email.opened"
	EventClicked        = "email.clicked"
	EventBounced        = "email.bounced"
	EventObjectionAdded = "email_tracking.objection_added"

	CodeSenderUnavailable = "email_sender_unavailable"

	LongestAddress = 320
)

var Contract = module.Contract{Name: "email", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: "email.mailbox_oauth", Kind: module.ExtensionPointKey, Description: "Owner-managed mailbox OAuth connection, token acquisition and recovery"},
	{Key: "email.mailbox_provider", Kind: module.ExtensionPointKey, Description: "Native mailbox provider operations and credential persistence callbacks"},
	{Key: "email.sender", Kind: module.ExtensionPointKey, Description: "Transactional scoped email enqueue"},
	{Key: "email.engagement_projection", Kind: module.ExtensionPointKey, Description: "Owner-controlled transactional email engagement maintenance"},
}}

type Address struct {
	Address string  `json:"address"`
	Name    *string `json:"name,omitempty"`
}

type RecordInput struct {
	Type string `json:"record_type"`
	ID   string `json:"record_id"`
}

type Send struct {
	payload.Strict
	MailboxID   *string      `json:"mailbox_id"`
	To          []Address    `json:"to,default"`
	Cc          []Address    `json:"cc,default"`
	Bcc         []Address    `json:"bcc,default"`
	Subject     *string      `json:"subject"`
	HTML        *string      `json:"body_html"`
	Text        *string      `json:"body_text"`
	TemplateID  *string      `json:"template_id"`
	Record      *RecordInput `json:"record"`
	ReplyTo     *string      `json:"reply_to_message_id"`
	Attachments []string     `json:"attachment_file_ids,default"`
	ScheduledAt *time.Time   `json:"scheduled_at"`
	Tracking    *bool        `json:"tracking"`
	IP          *string      `json:"ip"`
}

type Sent struct {
	EmailID   string
	ThreadID  string
	MailboxID string
}

type Preview struct {
	TemplateID *string
	Subject    *string
	HTML       *string
	Record     *change.Ref
}

type Rendered struct {
	Subject string
	HTML    string
	Text    string
	Missing []string
}

type Sender interface {
	Send(ctx context.Context, command *Send) (*Sent, error)
	Preview(ctx context.Context, wanted *Preview) (*Rendered, error)
	Enqueue(ctx context.Context, tx *database.Tx, command *Send) (string, error)
}

func FindSender(ctx context.Context) (Sender, error) {
	return module.Require[Sender](ctx, CodeSenderUnavailable, "email sending is not enabled")
}

type Engagement struct {
	LastContactedAt *time.Time
	LastReceivedAt  *time.Time
	LastSentAt      *time.Time
	Interactions    int64
	LastContactedBy *string
}

type EngagementProjection struct {
	RecordType string
	Refresh    func(ctx context.Context, id string, read func(ctx context.Context, tx *database.Tx) (*Engagement, error)) error
}

type AutomationReader interface {
	TemplateKeys(ctx context.Context) (map[string]string, error)
	TemplateIDs(ctx context.Context, tx *database.Tx) (map[string]string, error)
	ObjectionHash(ctx context.Context, id string) (*string, error)
	HasObjection(ctx context.Context, addressHash string) (bool, error)
	SendableMailbox(ctx context.Context, ownerID string, id *string) (*string, error)
}

func NormalizeAddress(written string) (address, problem string) {
	address = strings.ToLower(strings.TrimSpace(strings.TrimRight(strings.TrimLeft(strings.TrimSpace(written), "<"), ">")))
	switch {
	case address == "":
		return "", "must not be empty"
	case utf8.RuneCountInString(address) > LongestAddress:
		return "", "must have at most 320 characters"
	}
	at := strings.LastIndex(address, "@")
	domain := address[at+1:]
	if at < 1 || !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") ||
		strings.ContainsFunc(address, func(letter rune) bool { return unicode.IsSpace(letter) || strings.ContainsRune("<>,;", letter) }) {
		return "", "must be a valid e-mail address"
	}
	return address, ""
}

func AddressHash(written string) string {
	address, problem := NormalizeAddress(written)
	if problem != "" {
		address = strings.ToLower(strings.TrimSpace(written))
	}
	sum := sha256.Sum256([]byte(address))
	return hex.EncodeToString(sum[:])
}
