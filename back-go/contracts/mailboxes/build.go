package mailboxes

import (
	netmail "net/mail"

	"aphel/clock"
	"aphel/contracts/email"
	"aphel/fault"
	"aphel/mail"
	"aphel/mailtext"
)

func invalidMessage(message string) error {
	return fault.New(fault.Validation, CodeInvalidMessage, message)
}

func written(addresses []email.Address) ([]mail.Address, error) {
	found := make([]mail.Address, len(addresses))
	for index, address := range addresses {
		if _, err := netmail.ParseAddress(address.Address); err != nil {
			return nil, invalidMessage("an e-mail address is invalid")
		}
		found[index].Address = address.Address
		if address.Name != nil {
			found[index].Name = *address.Name
		}
	}
	return found, nil
}

func (o *Outgoing) Build() ([]byte, error) {
	draft := &mail.Draft{Subject: o.Subject, Text: o.Text, HTML: o.HTML, MessageID: mailtext.MessageID(o.MessageID), InReplyTo: mailtext.MessageID(o.InReplyTo)}
	if draft.MessageID == "" {
		return nil, invalidMessage("missing message id")
	}
	from, err := written([]email.Address{o.From})
	if err != nil {
		return nil, err
	}
	draft.From = from[0]
	for target, addresses := range map[*[]mail.Address][]email.Address{&draft.To: o.To, &draft.Cc: o.Cc, &draft.Bcc: o.Bcc} {
		if *target, err = written(addresses); err != nil {
			return nil, err
		}
	}
	for _, id := range o.References {
		if known := mailtext.MessageID(id); known != "" && len(draft.References) < mostReferences {
			draft.References = append(draft.References, known)
		}
	}
	for _, attachment := range o.Attachments {
		file := mail.Attachment{Name: attachment.Name, Type: attachment.Type, Content: attachment.Content}
		if attachment.Inline {
			file.ContentID = attachment.ContentID
		}
		draft.Attachments = append(draft.Attachments, file)
	}
	return draft.Encode(clock.Now()), nil
}
