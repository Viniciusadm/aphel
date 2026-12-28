package email

import (
	"context"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/email"
	"aphel/database"
	"aphel/tenant"
)

const (
	selectThread = "SELECT t.id, t.mailbox_id, m.user_id, COALESCE(u.display_name, ''), m.address, t.subject, t.visibility, m.default_visibility, t.message_count, t.snippet, " +
		"t.last_direction, t.first_message_at, t.last_message_at "
	fromThreads = "FROM email_threads t JOIN mailboxes m ON m.id = t.mailbox_id LEFT JOIN users u ON u.id = m.user_id WHERE "
	delivered   = "e.status IN ('received', 'sent') AND e.kind = 'message'"
	happenedAt  = "COALESCE(e.sent_at, e.created_at)"
)

func scanThread(row database.Row) (*Thread, error) {
	found := &Thread{Participants: []Participant{}, Records: []Link{}}
	var usual Visibility
	err := row.Scan(&found.ID, &found.MailboxID, &found.Owner.ID, &found.Owner.Name, &found.MailboxAddress, &found.Subject, &found.chosen, &usual, &found.Messages,
		&found.Snippet, &found.LastDirection, &found.FirstMessageAt, &found.LastMessageAt)
	found.IsDefault, found.Visibility = found.chosen == nil, usual
	if found.chosen != nil {
		found.Visibility = *found.chosen
	}
	return found, err
}

func findThread(ctx context.Context, id string) (*Thread, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, scanThread, selectThread+fromThreads+"t.id = ?", id)
	if err != nil || found == nil {
		return nil, err
	}
	return *found, nil
}

func threadsWhere(ctx context.Context, offset, limit int, condition string, arguments ...any) ([]*Thread, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM email_threads t JOIN mailboxes m ON m.id = t.mailbox_id WHERE "+condition, arguments...)
	if err != nil || *total == 0 {
		return nil, 0, err
	}
	found, err := database.All(ctx, db, scanThread, selectThread+fromThreads+condition+
		" ORDER BY t.last_message_at IS NULL, t.last_message_at DESC, t.id DESC LIMIT ? OFFSET ?", append(arguments, limit, offset)...)
	return found, *total, err
}

func threadsOfRecord(ctx context.Context, subject change.Ref, viewer string, offset, limit int) ([]*Thread, int, error) {
	return threadsWhere(ctx, offset, limit, "EXISTS (SELECT 1 FROM email_record_links l WHERE l.thread_id = t.id AND l.record_type = ? AND l.record_id = ?) "+
		"AND (m.user_id = ? OR COALESCE(t.visibility, m.default_visibility) <> 'private')", subject.Type, subject.ID, viewer)
}

func threadsOfOwner(ctx context.Context, ownerID string, offset, limit int) ([]*Thread, int, error) {
	return threadsWhere(ctx, offset, limit, "m.user_id = ?", ownerID)
}

func threadsOfMailbox(ctx context.Context, mailboxID string, offset, limit int) ([]*Thread, int, error) {
	return threadsWhere(ctx, offset, limit, "t.mailbox_id = ?", mailboxID)
}

func threadWithAnyOf(ctx context.Context, mailboxID string, headers []string) (*string, error) {
	if len(headers) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	hashes := make([]string, len(headers))
	for index, header := range headers {
		hashes[index] = headerHash(header)
	}
	return database.SelectFirst(ctx, db, database.Value[string], database.NewStatement("SELECT thread_id FROM email_messages WHERE mailbox_id = ? AND message_id_hash IN ", mailboxID).
		AddList(hashes).Add(" ORDER BY created_at DESC LIMIT 1"))
}

func insertThread(ctx context.Context, tx *database.Tx, id, mailboxID, subject string, now time.Time) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO email_threads (id, mailbox_id, subject, visibility, created_at, updated_at) VALUES (?, ?, ?, NULL, ?, ?)", id, mailboxID, subject, now, now)
	return err
}

func refreshThread(ctx context.Context, tx *database.Tx, id string, now time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE email_threads t LEFT JOIN (SELECT thread_id, COUNT(*) AS total, MIN("+happenedAt+") AS first_at, MAX("+happenedAt+") AS last_at "+
		"FROM email_messages e WHERE thread_id = ? AND status IN ('received', 'sent') GROUP BY thread_id) s ON s.thread_id = t.id "+
		"LEFT JOIN (SELECT preview, direction, subject FROM email_messages e WHERE thread_id = ? AND status IN ('received', 'sent') ORDER BY "+happenedAt+" DESC, id DESC LIMIT 1) l ON TRUE "+
		"SET t.message_count = COALESCE(s.total, 0), t.first_message_at = s.first_at, t.last_message_at = s.last_at, t.snippet = COALESCE(l.preview, ''), "+
		"t.last_direction = l.direction, t.subject = CASE WHEN t.subject = '' THEN COALESCE(l.subject, '') ELSE t.subject END, t.updated_at = ? WHERE t.id = ?", id, id, now, id)
	return err
}

func saveVisibility(ctx context.Context, tx *database.Tx, id string, chosen *Visibility) error {
	_, err := database.Exec(ctx, tx, "UPDATE email_threads SET visibility = ?, updated_at = ? WHERE id = ?", chosen, clock.Now(), id)
	return err
}

func fillThreads(ctx context.Context, threads []*Thread) error {
	if len(threads) == 0 {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	ids, byID := make([]string, len(threads)), make(map[string]*Thread, len(threads))
	for index, thread := range threads {
		ids[index], byID[thread.ID] = thread.ID, thread
	}
	_, err = database.Select(ctx, db, func(row database.Row) (added Link, err error) {
		var owner string
		if err = row.Scan(&owner, &added.RecordType, &added.RecordID, &added.Origin); err == nil {
			byID[owner].Records = append(byID[owner].Records, added)
		}
		return added, err
	}, database.NewStatement("SELECT thread_id, record_type, record_id, origin FROM email_record_links WHERE thread_id IN ").AddList(ids).Add(" ORDER BY thread_id, created_at, id"))
	if err != nil {
		return err
	}
	_, err = database.Select(ctx, db, func(row database.Row) (added Participant, err error) {
		var owner string
		var first, position any
		if err = row.Scan(&owner, &added.Role, &added.Address, &added.Name, &added.ContactID, &first, &position); err == nil {
			byID[owner].Participants = append(byID[owner].Participants, added)
		}
		return added, err
	}, database.NewStatement("SELECT e.thread_id, p.role, p.address, MAX(p.name), MAX(p.contact_id), MIN("+happenedAt+") AS first_at, MIN(p.position) AS place "+
		"FROM email_participants p JOIN email_messages e ON e.id = p.message_id WHERE e.thread_id IN ").AddList(ids).
		Add(" GROUP BY e.thread_id, p.role, p.address ORDER BY e.thread_id, FIELD(p.role, 'from', 'to', 'cc', 'bcc', 'reply_to'), first_at, place"))
	return err
}

func linkThread(ctx context.Context, tx *database.Tx, threadID string, subject change.Ref, origin string, now time.Time) error {
	var author *string
	if origin == manual {
		scope, err := access.From(ctx)
		if err != nil {
			return err
		}
		author = &scope.UserID
	}
	_, err := database.Exec(ctx, tx, "INSERT INTO email_record_links (id, thread_id, record_type, record_id, origin, created_by, created_at) SELECT ?, t.id, ?, ?, ?, ?, ? "+
		"FROM email_threads t WHERE t.id = ? ON DUPLICATE KEY UPDATE origin = IF(? = 'manual', 'manual', email_record_links.origin)",
		clock.NewID(), subject.Type, subject.ID, origin, author, now, threadID, origin)
	return err
}

func unlinkThread(ctx context.Context, tx *database.Tx, threadID string, subject change.Ref) (bool, error) {
	removed, err := database.Exec(ctx, tx, "DELETE FROM email_record_links WHERE thread_id = ? AND record_type = ? AND record_id = ?", threadID, subject.Type, subject.ID)
	return removed == 1, err
}

func setContact(ctx context.Context, tx *database.Tx, threadIDs []string, address, contactID string) error {
	_, err := database.Run(ctx, tx, database.NewStatement("UPDATE email_participants p JOIN email_messages e ON e.id = p.message_id SET p.contact_id = ? WHERE p.address = ? AND e.thread_id IN ", contactID, address).
		AddList(threadIDs))
	return err
}

func hasExchanged(ctx context.Context, mailboxID, address string, direction Direction) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	roles := []string{string(toRole), string(ccRole), string(bccRole)}
	if direction == inbound {
		roles = []string{string(fromRole)}
	}
	found, err := database.SelectFirst(ctx, db, database.Value[int], database.NewStatement("SELECT 1 FROM email_messages e JOIN email_participants p ON p.message_id = e.id "+
		"WHERE e.mailbox_id = ? AND e.direction = ? AND e.status IN ('received', 'sent') AND p.address = ? AND p.role IN ", mailboxID, direction, address).AddList(roles).Add(" LIMIT 1"))
	return found != nil, err
}

func threadsWithAddress(ctx context.Context, mailboxID, address string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string],
		"SELECT DISTINCT e.thread_id FROM email_participants p JOIN email_messages e ON e.id = p.message_id WHERE p.address = ? AND e.mailbox_id = ?", address, mailboxID)
}

func readEngagement(ctx context.Context, tx *database.Tx, subject change.Ref) (*contract.Engagement, error) {
	return database.First(ctx, tx, func(row database.Row) (found contract.Engagement, err error) {
		return found, row.Scan(&found.LastContactedAt, &found.LastReceivedAt, &found.LastSentAt, &found.Interactions, &found.LastContactedBy)
	}, "SELECT MAX("+happenedAt+"), MAX(CASE WHEN e.direction = 'inbound' THEN "+happenedAt+" END), MAX(CASE WHEN e.direction = 'outbound' THEN "+happenedAt+" END), COUNT(DISTINCT e.id), "+
		"(SELECT m.user_id FROM email_record_links l JOIN email_messages e ON e.thread_id = l.thread_id JOIN mailboxes m ON m.id = e.mailbox_id "+
		"WHERE l.record_type = ? AND l.record_id = ? AND "+delivered+" ORDER BY "+happenedAt+" DESC, e.id DESC LIMIT 1) "+
		"FROM email_record_links l JOIN email_messages e ON e.thread_id = l.thread_id WHERE l.record_type = ? AND l.record_id = ? AND "+delivered,
		subject.Type, subject.ID, subject.Type, subject.ID)
}
