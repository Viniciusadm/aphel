package email

import (
	"context"

	"aphel/change"
	"aphel/database"
	"aphel/tenant"
)

func threadVisibleTo(ctx context.Context, threadID, userID string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return database.Exists(ctx, db, "SELECT 1 FROM email_threads t JOIN mailboxes m ON m.id = t.mailbox_id WHERE t.id = ? AND (m.user_id = ? OR "+
		"COALESCE(t.visibility, m.default_visibility) <> 'private')", threadID, userID)
}

func onlyVisibleMail(s *database.Statement, viewer string, subject change.Ref, allowed bool) {
	s.Add(" AND (NOT (e.event_type LIKE 'email.%' OR e.event_type LIKE 'email!_thread.%' ESCAPE '!')")
	if allowed {
		s.Add(" OR (e.record_type = ? AND e.record_id = ? AND EXISTS (SELECT 1 FROM email_threads et JOIN mailboxes em ON em.id = et.mailbox_id "+
			"WHERE et.id = JSON_UNQUOTE(JSON_EXTRACT(e.payload, '$.thread_id')) AND (em.user_id = ? OR COALESCE(et.visibility, em.default_visibility) <> 'private')))",
			subject.Type, subject.ID, viewer)
	}
	s.Add(")")
}

func threadsWithIDs(ctx context.Context, ids []string) (map[string]*Thread, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.Select(ctx, db, scanThread, database.NewStatement(selectThread+fromThreads+"t.id IN ").AddList(ids))
	threads := map[string]*Thread{}
	for _, thread := range found {
		threads[thread.ID] = thread
	}
	return threads, err
}

func scanExcerpt(row database.Row) (*Message, error) {
	message, from := &Message{}, Participant{Role: fromRole}
	var address *string
	err := row.Scan(&message.ID, &message.Subject, &message.Preview, &message.Direction, &address, &from.Name, &from.ContactID)
	if address != nil {
		from.Address = *address
		message.Participants = []Participant{from}
	}
	return message, err
}

func excerptsOf(ctx context.Context, ids []string) (map[string]*Message, error) {
	excerpts := map[string]*Message{}
	if len(ids) == 0 {
		return excerpts, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.Select(ctx, db, scanExcerpt, database.NewStatement("SELECT e.id, e.subject, e.preview, e.direction, p.address, p.name, p.contact_id "+
		"FROM email_messages e LEFT JOIN email_participants p ON p.message_id = e.id AND p.role = 'from' WHERE e.id IN ").AddList(ids))
	for _, message := range found {
		excerpts[message.ID] = message
	}
	return excerpts, err
}
