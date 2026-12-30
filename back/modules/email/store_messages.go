package email

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/mailboxes"
	"aphel/database"
	"aphel/tenant"
)

const selectMessage = "SELECT e.id, e.mailbox_id, e.thread_id, e.direction, e.kind, e.status, e.message_id_header, e.in_reply_to, e.references_header, " +
	"e.report_for_message_id, e.provider_message_id, e.subject, e.preview, e.body_file_id, bf.storage_key, e.has_html, e.tracking_enabled, e.sent_at, e.scheduled_at, " +
	"e.opened_at, e.open_count, e.clicked_at, e.click_count, e.replied_at, e.bounced_at, e.failure_reason, e.created_by, e.created_at " +
	"FROM email_messages e LEFT JOIN files bf ON bf.id = e.body_file_id AND bf.deleted_at IS NULL WHERE "

func headerHash(written string) string {
	id := headerID(written)
	if id == "" {
		id = strings.TrimSpace(written)
	}
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

func scanMessage(row database.Row) (*Message, error) {
	found, references := &Message{Tracking: new(Tracking), Participants: []Participant{}, Attachments: []Attachment{}}, (*string)(nil)
	err := row.Scan(&found.ID, &found.mailboxID, &found.ThreadID, &found.Direction, &found.Kind, &found.Status, &found.header, &found.inReplyTo, &references,
		&found.reportFor, &found.providerID, &found.Subject, &found.Preview, &found.bodyFileID, &found.bodyKey, &found.hasHTML, &found.tracked, &found.SentAt, &found.ScheduledAt,
		&found.Tracking.OpenedAt, &found.Tracking.Opens, &found.Tracking.ClickedAt, &found.Tracking.Clicks, &found.Tracking.RepliedAt, &found.Tracking.BouncedAt,
		&found.Failure, &found.CreatedBy, &found.createdAt)
	if references != nil {
		found.references = readReferences(*references)
	}
	found.Tracking.Enabled = found.tracked
	return found, err
}

func messagesWhere(ctx context.Context, condition string, arguments ...any) ([]*Message, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.All(ctx, db, scanMessage, selectMessage+condition, arguments...)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	ids, byID := make([]string, len(found)), make(map[string]*Message, len(found))
	for index, message := range found {
		ids[index], byID[message.ID] = message.ID, message
	}
	_, err = database.Select(ctx, db, func(row database.Row) (added Participant, err error) {
		var owner string
		if err = row.Scan(&owner, &added.Role, &added.Address, &added.Name, &added.ContactID); err == nil {
			byID[owner].Participants = append(byID[owner].Participants, added)
		}
		return added, err
	}, database.NewStatement("SELECT message_id, role, address, name, contact_id FROM email_participants WHERE message_id IN ").AddList(ids).Add(" ORDER BY message_id, role, position"))
	if err != nil {
		return nil, err
	}
	_, err = database.Select(ctx, db, func(row database.Row) (added Attachment, err error) {
		var owner string
		if err = row.Scan(&added.ID, &owner, &added.FileID, &added.Name, &added.Type, &added.Size, &added.ContentID, &added.Inline, &added.storageKey); err == nil {
			byID[owner].Attachments = append(byID[owner].Attachments, added)
		}
		return added, err
	}, database.NewStatement("SELECT a.id, a.message_id, a.file_id, a.name, a.mime_type, a.size, a.content_id, a.inline, f.storage_key FROM email_attachments a "+
		"LEFT JOIN files f ON f.id = a.file_id AND f.deleted_at IS NULL WHERE a.message_id IN ").AddList(ids).Add(" ORDER BY a.message_id, a.name, a.id"))
	return found, err
}

func oneMessage(ctx context.Context, condition string, arguments ...any) (*Message, error) {
	found, err := messagesWhere(ctx, condition+" LIMIT 1", arguments...)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return found[0], nil
}

func findMessage(ctx context.Context, id string) (*Message, error) {
	return oneMessage(ctx, "e.id = ?", id)
}

func messageWithHeader(ctx context.Context, header string) (*Message, error) {
	return oneMessage(ctx, "e.message_id_hash = ? ORDER BY e.direction = 'outbound' DESC, e.created_at", headerHash(header))
}

func messagesOfThread(ctx context.Context, threadID string) ([]*Message, error) {
	return messagesWhere(ctx, "e.thread_id = ? ORDER BY COALESCE(e.sent_at, e.scheduled_at, e.created_at), e.id", threadID)
}

func hasMessage(ctx context.Context, mailboxID, header string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return database.Exists(ctx, db, "SELECT 1 FROM email_messages WHERE mailbox_id = ? AND message_id_hash = ? LIMIT 1", mailboxID, headerHash(header))
}

func insertMessage(ctx context.Context, tx *database.Tx, added *Message, now time.Time) (bool, error) {
	var references *string
	if len(added.references) > 0 {
		written := "<" + strings.Join(added.references, "> <") + ">"
		references = &written
	}
	created, err := database.Exec(ctx, tx, "INSERT INTO email_messages (id, mailbox_id, thread_id, direction, kind, status, message_id_header, message_id_hash, in_reply_to, "+
		"references_header, report_for_message_id, provider_message_id, subject, preview, body_file_id, has_html, has_attachments, tracking_enabled, sent_at, scheduled_at, "+
		"created_by, created_at, updated_at) VALUES ("+database.Marks(23)+") ON DUPLICATE KEY UPDATE id = id",
		added.ID, added.mailboxID, added.ThreadID, added.Direction, added.Kind, added.Status, added.header, headerHash(added.header), added.inReplyTo,
		references, added.reportFor, added.providerID, added.Subject, *added.Preview, added.bodyFileID, added.hasHTML, len(added.Attachments) > 0, added.tracked,
		added.SentAt, added.ScheduledAt, added.CreatedBy, now, now)
	if err != nil || created != 1 {
		return false, err
	}
	if len(added.Participants) > 0 {
		statement := database.NewStatement("INSERT INTO email_participants (id, message_id, role, address, name, contact_id, position) VALUES ")
		for index, one := range added.Participants {
			separate(statement, index).Add("(?, ?, ?, ?, ?, ?, ?)", clock.NewID(), added.ID, one.Role, one.Address, one.Name, one.ContactID, index)
		}
		if _, err := database.Run(ctx, tx, statement); err != nil {
			return false, err
		}
	}
	if len(added.Attachments) == 0 {
		return true, nil
	}
	statement := database.NewStatement("INSERT INTO email_attachments (id, message_id, file_id, name, mime_type, size, content_id, inline) VALUES ")
	for index, one := range added.Attachments {
		separate(statement, index).Add("(?, ?, ?, ?, ?, ?, ?, ?)", clock.NewID(), added.ID, one.FileID, one.Name, one.Type, one.Size, one.ContentID, one.Inline)
	}
	_, err = database.Run(ctx, tx, statement)
	return err == nil, err
}

func separate(statement *database.Statement, index int) *database.Statement {
	if index > 0 {
		statement.Add(", ")
	}
	return statement
}

func moveStatus(ctx context.Context, tx *database.Tx, id string, from, to Status) (bool, error) {
	changed, err := database.Exec(ctx, tx, "UPDATE email_messages SET status = ?, updated_at = ? WHERE id = ? AND status = ?", to, clock.Now(), id, from)
	return changed == 1, err
}

func markSent(ctx context.Context, tx *database.Tx, message *Message, delivered *mailboxes.Sent, now time.Time) error {
	statement := database.NewStatement("UPDATE email_messages SET updated_at = ?, status = 'sent', provider_message_id = ?, sent_at = ?, failure_reason = NULL", now, delivered.ProviderID, now)
	if returned := headerID(delivered.MessageID); returned != "" && returned != message.header {
		statement.Add(", message_id_header = ?, message_id_hash = ?", returned, headerHash(returned))
	}
	_, err := database.Run(ctx, tx, statement.Add(" WHERE id = ?", message.ID))
	return err
}

func markFailed(ctx context.Context, tx *database.Tx, id, reason string, now time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE email_messages SET updated_at = ?, status = 'failed', failure_reason = ? WHERE id = ?", now, reason, id)
	return err
}

type engagement struct{ moment, counter string }

var (
	openedMail  = engagement{"opened_at", ", open_count = open_count + 1"}
	clickedMail = engagement{"clicked_at", ", click_count = click_count + 1"}
	repliedMail = engagement{"replied_at", ""}
	bouncedMail = engagement{"bounced_at", ""}
)

func recordEngagement(ctx context.Context, tx *database.Tx, id string, reached engagement, at time.Time) (first bool, err error) {
	before, err := database.First(ctx, tx, database.Value[*time.Time], "SELECT "+reached.moment+" FROM email_messages WHERE id = ? FOR UPDATE", id)
	if err != nil || before == nil {
		return false, err
	}
	_, err = database.Exec(ctx, tx, "UPDATE email_messages SET "+reached.moment+" = COALESCE("+reached.moment+", ?)"+reached.counter+", updated_at = ? WHERE id = ?", at, at, id)
	return *before == nil, err
}
