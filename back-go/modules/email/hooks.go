package email

import (
	"cmp"
	"strings"
	"unicode/utf8"

	"aphel/change"
	contract "aphel/contracts/email"
	"aphel/contracts/mailboxes"
	"aphel/fault"
	"aphel/module"
)

const outgoingKey = "email.outgoing"

type Outgoing struct {
	MailboxID string
	SenderID  string
	From      contract.Address
	To        []contract.Address
	Cc        []contract.Address
	Bcc       []contract.Address
	Subject   string
	Body      Body
	Record    *change.Ref
	ThreadID  *string
	Scheduled bool
	Tracking  bool
}

type Linking struct {
	MailboxID    string
	OwnerID      string
	ThreadID     string
	MessageID    string
	Direction    Direction
	Kind         mailboxes.Kind
	From         *string
	Participants []string
	ContactIDs   []string
	Records      []change.Ref
}

var (
	OutgoingEmail  = &module.Hook[Outgoing]{Key: "OutgoingEmail", Args: "OutgoingMessage", Kind: module.Filter}
	InboundLinking = &module.Hook[Linking]{Key: "InboundLinking", Args: "LinkingEmail", Kind: module.Filter}
)

func forwardedOutgoing() []any {
	return OutgoingEmail.Forward(module.Forwarding[Outgoing]{
		Hook: module.PluginHook{Key: outgoingKey, RecordType: "email", Kind: module.Filter, Description: outgoingDescription},
		RecordID: func(message *Outgoing) string {
			if message.Record != nil {
				return message.Record.ID
			}
			if message.ThreadID != nil {
				return *message.ThreadID
			}
			return ""
		},
		RecordType: func(message *Outgoing) string {
			if message.Record == nil {
				return ""
			}
			return message.Record.Type
		},
		Values: func(message *Outgoing) any { return message.values() },
		Apply:  (*Outgoing).patch,
	})
}

type namedAddress struct {
	Address string  `json:"address"`
	Name    *string `json:"name"`
}

func named(addresses []contract.Address) []namedAddress {
	written := make([]namedAddress, len(addresses))
	for index := range addresses {
		written[index] = namedAddress(addresses[index])
	}
	return written
}

func (o *Outgoing) values() any {
	return map[string]any{
		"mailbox_id": o.MailboxID, "sender_id": o.SenderID, "from": namedAddress(o.From), "to": named(o.To), "cc": named(o.Cc), "bcc": named(o.Bcc),
		"subject": o.Subject, "body": o.Body, "record": o.Record, "thread_id": o.ThreadID, "scheduled": o.Scheduled, "tracking": o.Tracking,
	}
}

func badPatch(problem string) error {
	return fault.New(fault.Validation, "", "invalid "+outgoingKey+" patch: "+problem)
}

func (o *Outgoing) patch(patches []map[string]any) error {
	for _, patch := range patches {
		if written, present := patch["subject"]; present {
			subject, err := patchedSubject(written)
			if err != nil {
				return err
			}
			o.Subject = subject
		}
		if written, present := patch["body"]; present {
			if err := o.Body.patch(written); err != nil {
				return err
			}
		}
	}
	return nil
}

func patchedSubject(written any) (string, error) {
	subject, text := written.(string)
	subject = strings.TrimSpace(subject)
	problem := ""
	switch {
	case !text:
		problem = "subject must be a string"
	case subject == "":
		problem = "subject must not be empty"
	case strings.ContainsAny(subject, "\r\n"):
		problem = "subject must be a single line"
	case utf8.RuneCountInString(subject) > longestSubject:
		problem = "subject is too long"
	default:
		return subject, nil
	}
	return "", badPatch(problem)
}

func (b *Body) patch(written any) error {
	parts, object := written.(map[string]any)
	if !object {
		return badPatch("body must be an object with text and/or html")
	}
	next := *b
	for name, target := range map[string]**string{"text": &next.Text, "html": &next.HTML} {
		value, present := parts[name]
		if !present {
			continue
		}
		text, isText := value.(string)
		if !isText && value != nil {
			return badPatch("body." + name + " must be a string or null")
		}
		if *target = nil; isText {
			*target = &text
		}
	}
	if next.HTML != nil && parts["html"] != nil {
		next.HTML = cleaned(*next.HTML)
	}
	switch {
	case next.Text == nil && next.HTML == nil:
		return badPatch("body must keep text or html")
	case next.size() > longestBody:
		return badPatch("body is too large")
	}
	*b = next
	return nil
}

func (b *Body) size() int { return len(textOr(b.Text)) + len(textOr(b.HTML)) }

func textOr(text *string) string { return *cmp.Or(text, new(string)) }
