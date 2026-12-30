package esign

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/mail"
	"aphel/organization"
)

const mostRecipients = 10

type writtenLetter struct {
	Recipients []string `json:"recipients"`
	Message    *string  `json:"message"`
}

func (l *writtenLetter) check() error {
	var recipients []string
	for _, written := range l.Recipients {
		if email := strings.ToLower(strings.TrimSpace(written)); email != "" {
			recipients = append(recipients, email)
		}
	}
	slices.Sort(recipients)
	l.Recipients = slices.Compact(recipients)
	var problems fault.Problems
	wrong := slices.ContainsFunc(l.Recipients, func(email string) bool { return !validEmail(email) })
	if wrong || len(l.Recipients) == 0 || len(l.Recipients) > mostRecipients {
		problems.Check("recipients", fmt.Sprintf("informe de 1 a %d e-mails válidos", mostRecipients))
	}
	if l.Message = checkedMessage(l.Message, &problems); len(problems) > 0 {
		return invalid("revise os dados do e-mail", problems...)
	}
	return nil
}

func (l *writtenLetter) compose(fileName, locale string) mail.Message {
	subject, body := "Signed document: ", "The signed document is attached."
	if strings.HasPrefix(locale, "pt") {
		subject, body = "Documento assinado: ", "Segue em anexo o documento assinado."
	}
	if l.Message != nil {
		body = *l.Message
	}
	return mail.Message{Subject: subject + fileName, Text: body, HTML: "<p>" + strings.ReplaceAll(mail.Escape(body), "\n", "<br>") + "</p>"}
}

func emailSigned(ctx context.Context, id string, letter writtenLetter) (*request, error) {
	if err := access.Require(ctx, canSend); err != nil {
		return nil, err
	}
	found, err := openRequest(ctx, id)
	if err != nil {
		return nil, err
	}
	if found.SignedFileID == nil {
		return nil, fault.New(fault.Unavailable, codeNotReady, "o PDF assinado ainda não está disponível")
	}
	if err := letter.check(); err != nil {
		return nil, err
	}
	file, err := files.Readable(ctx, *found.SignedFileID)
	if err != nil {
		return nil, err
	}
	content, err := contentOf(ctx, file)
	if err != nil {
		return nil, err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	message := letter.compose(found.FileName, profile.Locale)
	message.Attachments = []mail.Attachment{{Name: file.Name, Type: file.Type, Content: content}}
	for _, recipient := range letter.Recipients {
		message.To = recipient
		if err := mail.Send(ctx, message); err != nil {
			return nil, err
		}
	}
	complete, err := withSigners(ctx, *found)
	if err != nil {
		return nil, err
	}
	sent := &complete[0]
	return sent, transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		return sent.announce(ctx, tx, eventEmailed, map[string]any{"signed_file_id": *found.SignedFileID, "recipients": len(letter.Recipients)},
			[]change.Field{{Field: "emailed_to", New: strings.Join(letter.Recipients, ", ")}})
	})
}
