package email

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/mailboxes"
	"aphel/files"
)

const (
	longestPreview = 280

	defaultHistory = 90
	longestHistory = 3650

	threadType  = "email.email_thread"
	messageType = "email.email_message"
)

type Visibility string

const (
	private  Visibility = "private"
	metadata Visibility = "metadata"
	shared   Visibility = "shared"
)

func parseVisibility(written string) (Visibility, bool) {
	known := Visibility(strings.TrimSpace(written))
	return known, slices.Contains([]Visibility{private, metadata, shared}, known)
}

type Access string

const (
	hidden   Access = ""
	partial  Access = "metadata"
	complete Access = "full"
)

func (v Visibility) accessOf(owner bool) Access {
	switch {
	case owner || v == shared:
		return complete
	case v == metadata:
		return partial
	}
	return hidden
}

type Direction string

const (
	inbound  Direction = "inbound"
	outbound Direction = "outbound"
)

type Status string

const (
	received  Status = "received"
	scheduled Status = "scheduled"
	sending   Status = "sending"
	sent      Status = "sent"
	failed    Status = "failed"
	cancelled Status = "cancelled"
)

type Role string

const (
	fromRole    Role = "from"
	toRole      Role = "to"
	ccRole      Role = "cc"
	bccRole     Role = "bcc"
	replyToRole Role = "reply_to"
)

const (
	automatic = "automatic"
	manual    = "manual"
)

type Participant struct {
	Role      Role    `json:"role"`
	Address   string  `json:"address"`
	Name      *string `json:"name"`
	ContactID *string `json:"contact_id"`
}

type Link struct {
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
	Origin     string `json:"origin"`
}

func (l *Link) record() change.Ref { return change.Ref{Type: l.RecordType, ID: l.RecordID} }

type Attachment struct {
	ID        string  `json:"id"`
	FileID    string  `json:"file_id"`
	Name      string  `json:"name"`
	Type      string  `json:"mime_type"`
	Size      int64   `json:"size"`
	Inline    bool    `json:"inline"`
	ContentID *string `json:"-"`

	storageKey *string
}

type Body struct {
	Text *string `json:"text"`
	HTML *string `json:"html"`
}

type Tracking struct {
	Enabled   bool          `json:"enabled"`
	OpenedAt  *clock.Moment `json:"opened_at"`
	Opens     int           `json:"open_count"`
	ClickedAt *clock.Moment `json:"clicked_at"`
	Clicks    int           `json:"click_count"`
	RepliedAt *clock.Moment `json:"replied_at"`
	BouncedAt *clock.Moment `json:"bounced_at"`
}

type Message struct {
	ID           string         `json:"id"`
	ThreadID     string         `json:"thread_id"`
	Direction    Direction      `json:"direction"`
	Kind         mailboxes.Kind `json:"kind"`
	Status       Status         `json:"status"`
	Subject      string         `json:"subject"`
	Preview      *string        `json:"preview"`
	SentAt       *clock.Moment  `json:"sent_at"`
	ScheduledAt  *clock.Moment  `json:"scheduled_at"`
	Participants []Participant  `json:"participants"`
	Body         *Body          `json:"body"`
	Attachments  []Attachment   `json:"attachments"`
	Tracking     *Tracking      `json:"tracking"`
	Failure      *string        `json:"failure_reason"`
	CreatedBy    *string        `json:"created_by"`

	mailboxID  string
	header     string
	inReplyTo  *string
	references []string
	reportFor  *string
	providerID *string
	bodyFileID *string
	bodyKey    *string
	hasHTML    bool
	tracked    bool
	createdAt  time.Time
}

func (m *Message) with(role Role) []Participant {
	var chosen []Participant
	for _, participant := range m.Participants {
		if participant.Role == role {
			chosen = append(chosen, participant)
		}
	}
	return chosen
}

func (m *Message) seenWith(access Access, owner bool) *Message {
	if access != complete {
		m.Preview, m.Body, m.Attachments = nil, nil, []Attachment{}
	}
	if !owner {
		m.Tracking, m.Failure = nil, nil
	}
	return m
}

type Thread struct {
	ID             string        `json:"id"`
	MailboxID      string        `json:"mailbox_id"`
	Owner          files.User    `json:"owner"`
	MailboxAddress string        `json:"mailbox_address"`
	Subject        string        `json:"subject"`
	Visibility     Visibility    `json:"visibility"`
	IsDefault      bool          `json:"visibility_is_default"`
	Access         Access        `json:"access"`
	Messages       int           `json:"message_count"`
	Snippet        *string       `json:"snippet"`
	LastDirection  *Direction    `json:"last_direction"`
	FirstMessageAt *clock.Moment `json:"first_message_at"`
	LastMessageAt  *clock.Moment `json:"last_message_at"`
	Participants   []Participant `json:"participants"`
	Records        []Link        `json:"records"`

	chosen *Visibility
}

func (t *Thread) ownedBy(userID string) bool { return t.Owner.ID == userID }

func (t *Thread) link(subject change.Ref) *Link {
	for index := range t.Records {
		if t.Records[index].record() == subject {
			return &t.Records[index]
		}
	}
	return nil
}

type Detail struct {
	Thread
	Messages []*Message `json:"messages"`
}

var replyMarks = []string{"re:", "fw:", "fwd:", "res:", "enc:", "aw:", "wg:", "sv:"}

func plainSubject(written string) string {
	rest := strings.TrimSpace(written)
	for {
		mark := slices.IndexFunc(replyMarks, func(mark string) bool { return len(rest) >= len(mark) && strings.EqualFold(rest[:len(mark)], mark) })
		if mark < 0 {
			return strings.Join(strings.Fields(rest), " ")
		}
		rest = strings.TrimSpace(rest[len(replyMarks[mark]):])
	}
}

func replySubject(written string) string {
	return strings.TrimSpace("Re: " + plainSubject(written))
}

func previewOf(text string) string {
	var kept []string
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); !strings.HasPrefix(line, ">") {
			kept = append(kept, strings.Fields(line)...)
		}
	}
	return ellipsis(strings.Join(kept, " "), longestPreview)
}

func ellipsis(text string, most int) string {
	if utf8.RuneCountInString(text) <= most {
		return text
	}
	return firstRunes(text, most) + "…"
}

func firstRunes(text string, most int) string {
	for index := range text {
		if most == 0 {
			return text[:index]
		}
		most--
	}
	return text
}

func headerID(written string) string {
	id := strings.TrimSpace(strings.TrimRight(strings.TrimLeft(strings.TrimSpace(written), "<"), ">"))
	if strings.ContainsFunc(id, unicode.IsSpace) {
		return ""
	}
	return id
}

func readReferences(written string) []string {
	var ids []string
	for _, part := range strings.FieldsFunc(written, func(letter rune) bool { return unicode.IsSpace(letter) || letter == ',' }) {
		if id := headerID(part); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func shortened(written *string, most int) *string {
	if written == nil {
		return nil
	}
	short := firstRunes(*written, most)
	return &short
}

func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func domainOf(address string) string { return address[strings.LastIndex(address, "@")+1:] }
