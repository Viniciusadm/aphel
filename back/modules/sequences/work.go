package sequences

import (
	"context"
	"slices"
	"strings"

	"aphel/clock"
	"aphel/contracts/email"
	"aphel/contracts/tasks"
	"aphel/fault"
	"aphel/text"
)

func optionalText(written string) *string {
	if strings.TrimSpace(written) == "" {
		return nil
	}
	return &written
}

func (v *visit) send(ctx context.Context, address string, made *run) error {
	sender, err := email.FindSender(ctx)
	if err != nil {
		return err
	}
	composed, err := sender.Send(ctx, &email.Send{
		MailboxID: made.mailboxID, To: []email.Address{{Address: address}}, Subject: optionalText(v.step.Subject), HTML: v.step.HTML, TemplateID: v.step.TemplateID,
		Record: &email.RecordInput{Type: v.enrollment.recordType, ID: v.enrollment.ContactID}, ReplyTo: v.enrollment.lastEmailID,
	})
	if err != nil {
		return err
	}
	made.emailID, made.threadID, made.mailboxID = &composed.EmailID, &composed.ThreadID, &composed.MailboxID
	return nil
}

func (v *visit) draft(ctx context.Context) (title string, description *string, err error) {
	if v.step.Kind != manualEmail {
		return v.step.Title, nil, nil
	}
	sender, err := email.FindSender(ctx)
	if err != nil {
		return "", nil, err
	}
	wanted := &email.Preview{TemplateID: v.step.TemplateID, HTML: v.step.HTML, Record: v.enrollment.subject()}
	if v.step.Subject != "" {
		wanted.Subject = &v.step.Subject
	}
	rendered, err := sender.Preview(ctx, wanted)
	if err != nil {
		return "", nil, err
	}
	title = v.step.Title
	if title == "" {
		title = rendered.Subject
	}
	written := rendered.Subject
	if body := strings.TrimSpace(rendered.Text); body != "" {
		written += "\n\n" + body
	}
	return title, &written, nil
}

func typeFor(kind stepKind, known []tasks.Type) (string, error) {
	for _, key := range []string{kind.activityType(), "task"} {
		if place := slices.IndexFunc(known, func(one tasks.Type) bool { return one.Key == key }); place >= 0 {
			return known[place].ID, nil
		}
	}
	if len(known) == 0 {
		return "", fault.New(fault.Validation, "", "there is no active activity type")
	}
	return known[0].ID, nil
}

func (v *visit) createTask(ctx context.Context, made *run) error {
	title, description, err := v.draft(ctx)
	if err != nil {
		return err
	}
	if strings.TrimSpace(title) == "" {
		title = v.sequence.Name
	}
	known, err := tasks.Types(ctx, false)
	if err != nil {
		return err
	}
	kind, err := typeFor(v.step.Kind, known)
	if err != nil {
		return err
	}
	id, err := tasks.Create(ctx, &tasks.Draft{NewTask: tasks.NewTask{
		Title: text.Cut(title, longestTitle), TypeID: kind, DueAt: new(clock.Text(v.now)), OwnerID: &v.enrollment.EnrolledBy,
		RecordType: &v.enrollment.recordType, RecordID: &v.enrollment.ContactID, Description: description,
	}})
	made.activityID = &id
	return err
}
