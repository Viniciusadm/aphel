package email

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"aphel/contracts/mailboxes"
	"aphel/contracts/messaging"
	"aphel/mailtext"
)

const (
	mostChatFiles    = 50
	mostChatParents  = 30
	longestExternal  = 255
	longestChatTitle = 500
)

func inboundOf(email *mailboxes.Fetched, validity, uid uint64, own string) *messaging.Inbound {
	if email.From == nil {
		return nil
	}
	from := mailtext.Email(email.From.Address)
	if from == "" || from == own {
		return nil
	}
	readable := mailtext.Read(textOr(email.Text), textOr(email.HTML), email.Bulk)
	external := cmp.Or(mailtext.MessageID(email.MessageID), fmt.Sprintf("imap-%d-%d", validity, uid))
	arrived := &messaging.Inbound{
		ExternalID: mailtext.Truncate(external, longestExternal), From: from, FromName: optional(mailtext.SingleLine(textOr(email.From.Name), longestExternal)),
		Subject: optional(mailtext.SingleLine(email.Subject, longestChatTitle)), Body: mailtext.Truncate(mailtext.Clean(readable.Text), longestChat),
		Type: chatKind(email), InReplyTo: optional(mailtext.MessageID(email.InReplyTo)), References: []string{}, Attachments: chatFiles(email),
	}
	for _, reference := range email.References {
		if id := mailtext.MessageID(reference); id != "" && len(arrived.References) < mostChatParents {
			arrived.References = append(arrived.References, id)
		}
	}
	if email.Date != nil {
		moment := email.Date.Unix()
		arrived.SentAt = &moment
	}
	if email.HTML == nil {
		return arrived
	}
	if shown := displayable(*email.HTML, email.Attachments); shown != nil && (arrived.Body != "" || strings.Contains(*shown, "<img")) {
		arrived.HTML = &messaging.HTML{Content: *shown, Designed: readable.Designed}
	}
	return arrived
}

func chatKind(email *mailboxes.Fetched) string {
	switch kind := email.Kind(); {
	case kind.Automatic():
		return string(kind)
	case email.Text == nil && email.HTML == nil && len(email.Attachments) == 0:
		return "too_large"
	case email.Bulk:
		return messaging.BulkMessage
	}
	return "email"
}

func embedded(attachment *mailboxes.Attachment, html string) bool {
	id := strings.Trim(strings.TrimSpace(attachment.ContentID), "<>")
	return attachment.Inline && id != "" && strings.Contains(html, "cid:"+strings.ToLower(id))
}

func chatFiles(email *mailboxes.Fetched) []messaging.Attachment {
	found, html := []messaging.Attachment{}, strings.ToLower(textOr(email.HTML))
	for index := range email.Attachments {
		attachment := &email.Attachments[index]
		if len(attachment.Content) == 0 || embedded(attachment, html) || len(found) == mostChatFiles {
			continue
		}
		kind, _, _ := strings.Cut(attachment.Type, "/")
		if kind != "image" && kind != "video" {
			kind = "document"
		}
		ref := textOr(email.ProviderID) + "#" + strconv.Itoa(index)
		found = append(found, messaging.Attachment{Kind: kind, MimeType: optional(attachment.Type), Filename: filled(&attachment.Name), MediaRef: &ref})
	}
	return found
}
