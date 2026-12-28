package messaging

import (
	"context"
	"slices"
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/database"
	"aphel/mailtext"
	"aphel/tenant"
)

const (
	selectMessage = "SELECT id, conversation_id, channel_id, direction, external_id, sender, sender_name, subject, body, message_type, content, option_id, status, error_code, " +
		"error_message, in_reply_to, thread_references, sent_by_user_id, sent_by_service, provider_timestamp, sent_at, delivered_at, read_at, created_at, " +
		"(SELECT h.designed FROM messaging_message_html h WHERE h.message_id = messaging_messages.id) AS html_designed FROM messaging_messages WHERE "

	longestCode    = 64
	longestProblem = 500
)

func scanMessage(row database.Row) (*message, error) {
	found := new(message)
	err := row.Scan(&found.id, &found.conversationID, &found.channelID, &found.direction, &found.externalID, &found.sender, &found.senderName, &found.subject, &found.body,
		&found.kind, (*[]byte)(&found.content), &found.optionID, &found.status, &found.errorCode, &found.errorMessage, &found.inReplyTo, &found.references, &found.sentBy,
		&found.sentByService, &found.providerAt, &found.sentAt, &found.deliveredAt, &found.readAt, &found.createdAt, &found.designed)
	return found, err
}

func storedMessage(ctx context.Context, id string) (*message, error) {
	return one(ctx, scanMessage, selectMessage+"id = ?", id)
}

func sentMessage(ctx context.Context, channelID, externalID string) (*message, error) {
	return one(ctx, scanMessage, selectMessage+"channel_id = ? AND external_id = ? AND direction = 'out' LIMIT 1", channelID, externalID)
}

func lastReceived(ctx context.Context, conversationID string) (*message, error) {
	return one(ctx, scanMessage, selectMessage+"conversation_id = ? AND direction = 'in' ORDER BY created_at DESC, id DESC LIMIT 1", conversationID)
}

func lastWithFiles(ctx context.Context, conversationID string) (string, error) {
	return one(ctx, database.Value[string], "SELECT m.id FROM messaging_messages m WHERE m.conversation_id = ? AND m.direction = 'in' "+
		"AND EXISTS (SELECT 1 FROM messaging_attachments a WHERE a.message_id = m.id) ORDER BY m.created_at DESC, m.id DESC LIMIT 1", conversationID)
}

func messagesOf(ctx context.Context, conversationID string, limit int) ([]*message, error) {
	found, err := many(ctx, scanMessage, database.NewStatement(selectMessage+"conversation_id = ? ORDER BY created_at DESC, id DESC LIMIT ?", conversationID, limit))
	slices.Reverse(found)
	return found, err
}

func countMessages(ctx context.Context, conversationID string) (int, error) {
	return one(ctx, database.Value[int], "SELECT COUNT(*) FROM messaging_messages WHERE conversation_id = ?", conversationID)
}

type known struct {
	id        string
	direction string
}

func knownMessage(ctx context.Context, channelID, externalID string) (known, error) {
	return one(ctx, func(row database.Row) (found known, err error) { return found, row.Scan(&found.id, &found.direction) },
		"SELECT id, direction FROM messaging_messages WHERE channel_id = ? AND external_id = ? LIMIT 1", channelID, externalID)
}

func insertMessage(ctx context.Context, tx *database.Tx, added *message) (bool, error) {
	var content any
	if added.content != nil {
		content = string(added.content)
	}
	_, err := database.Exec(ctx, tx, "INSERT INTO messaging_messages (id, conversation_id, channel_id, direction, external_id, sender, sender_name, subject, body, message_type, content, "+
		"option_id, status, in_reply_to, thread_references, sent_by_user_id, sent_by_service, provider_timestamp, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		added.id, added.conversationID, added.channelID, added.direction, added.externalID, added.sender, added.senderName, added.subject, added.body, added.kind, content,
		added.optionID, added.status, added.inReplyTo, added.references, added.sentBy, added.sentByService, added.providerAt, added.createdAt)
	if database.Duplicated(err) {
		return false, nil
	}
	return err == nil, err
}

func saveHTML(ctx context.Context, tx *database.Tx, messageID string, html *messaging.HTML) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO messaging_message_html (message_id, designed, html) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE designed = VALUES(designed), html = VALUES(html)",
		messageID, html.Designed, html.Content)
	return err
}

func storedHTML(ctx context.Context, conversationID, messageID string) (*string, error) {
	return one(ctx, database.Value[*string], "SELECT h.html FROM messaging_message_html h JOIN messaging_messages m ON m.id = h.message_id WHERE m.id = ? AND m.conversation_id = ?",
		messageID, conversationID)
}

func rewriteBody(ctx context.Context, tx *database.Tx, stored *message, body string, before, after *string) error {
	if _, err := database.Exec(ctx, tx, "UPDATE messaging_messages SET body = ?, updated_at = updated_at WHERE id = ?", body, stored.id); err != nil {
		return err
	}
	_, err := database.Exec(ctx, tx, "UPDATE messaging_conversations SET last_message_preview = ?, updated_at = updated_at WHERE id = ? AND last_message_preview <=> ?",
		after, stored.conversationID, before)
	return err
}

func fillBody(ctx context.Context, tx *database.Tx, messageID, body string) error {
	if _, err := database.Exec(ctx, tx, "UPDATE messaging_messages SET body = ? WHERE id = ?", body, messageID); err != nil {
		return err
	}
	_, err := database.Exec(ctx, tx, "UPDATE messaging_conversations c JOIN messaging_messages m ON m.conversation_id = c.id SET c.last_message_preview = LEFT(?, 255) "+
		"WHERE m.id = ? AND c.last_message_preview IS NULL", body, messageID)
	return err
}

func claim(ctx context.Context, id string) (bool, error) {
	claimed, err := apply(ctx, "UPDATE messaging_messages SET status = 'sending' WHERE id = ? AND direction = 'out' AND status IN ('queued', 'sending')", id)
	return claimed > 0, err
}

func markSent(ctx context.Context, tx *database.Tx, id, externalID string, inReplyTo, references *string) error {
	_, err := database.Exec(ctx, tx, "UPDATE messaging_messages SET status = 'sent', external_id = ?, in_reply_to = ?, thread_references = ?, sent_at = ?, error_code = NULL, "+
		"error_message = NULL WHERE id = ?", externalID, inReplyTo, references, clock.Now(), id)
	return err
}

func markProblem(ctx context.Context, q database.Querier, id, status string, problem *messaging.Failure) error {
	_, err := database.Exec(ctx, q, "UPDATE messaging_messages SET status = ?, error_code = ?, error_message = ? WHERE id = ?", status, mailtext.Truncate(problem.Code, longestCode),
		mailtext.Truncate(problem.Message, longestProblem), id)
	return err
}

var progress = map[string]struct {
	column string
	before []string
}{
	sent:        {"sent_at", []string{"sending", queued}},
	"delivered": {"delivered_at", []string{"sending", queued, sent}},
	"read":      {"read_at", []string{"sending", queued, sent, "delivered"}},
}

func applyStatus(ctx context.Context, channelID string, update *messaging.StatusUpdate) (bool, error) {
	if update.Status == failed {
		var problem *string
		if update.Error != nil {
			problem = optional(mailtext.Truncate(*update.Error, longestProblem))
		}
		_, err := apply(ctx, "UPDATE messaging_messages SET status = 'failed', error_code = 'whatsapp_delivery_failed', error_message = ? "+
			"WHERE channel_id = ? AND external_id = ? AND direction = 'out' AND status <> 'read'", problem, channelID, update.ExternalID)
		return true, err
	}
	step, at := progress[update.Status], clock.Now()
	if update.At != nil {
		at = time.Unix(*update.At, 0).UTC()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	moved, err := database.Run(ctx, db, database.NewStatement("UPDATE messaging_messages SET status = ?, "+step.column+" = COALESCE("+step.column+", ?) "+
		"WHERE channel_id = ? AND external_id = ? AND direction = 'out' AND status IN ", update.Status, at, channelID, update.ExternalID).AddList(step.before))
	return moved > 0, err
}

const selectAttachment = "SELECT id, message_id, kind, mime_type, filename, size, file_id, media_ref, status, error, transcript, transcript_status, created_at FROM messaging_attachments WHERE "

func scanAttachment(row database.Row) (*attachment, error) {
	found := new(attachment)
	return found, row.Scan(&found.id, &found.messageID, &found.kind, &found.mimeType, &found.filename, &found.size, &found.fileID, &found.mediaRef, &found.status, &found.problem,
		&found.transcript, &found.transcriptStatus, &found.createdAt)
}

func attachmentsOf(ctx context.Context, messageIDs ...string) ([]*attachment, error) {
	if len(messageIDs) == 0 {
		return nil, nil
	}
	return many(ctx, scanAttachment, database.NewStatement(selectAttachment+"message_id IN ").AddList(messageIDs).Add(" ORDER BY created_at, id"))
}

func storedAttachment(ctx context.Context, id string) (*attachment, error) {
	return one(ctx, scanAttachment, selectAttachment+"id = ?", id)
}

func insertAttachments(ctx context.Context, tx *database.Tx, added []*attachment) error {
	statement := database.NewStatement("INSERT INTO messaging_attachments (id, message_id, kind, mime_type, filename, file_id, media_ref, status, created_at) VALUES ")
	for index, item := range added {
		if index > 0 {
			statement.Add(", ")
		}
		statement.Add("(?, ?, ?, ?, ?, ?, ?, ?, ?)", item.id, item.messageID, item.kind, item.mimeType, item.filename, item.fileID, item.mediaRef, item.status, item.createdAt)
	}
	_, err := database.Run(ctx, tx, statement)
	return err
}

func saveAttachment(ctx context.Context, tx *database.Tx, item *attachment) error {
	_, err := database.Exec(ctx, tx, "UPDATE messaging_attachments SET mime_type = ?, filename = ?, size = ?, file_id = ?, status = ?, error = ?, transcript = ?, transcript_status = ? WHERE id = ?",
		item.mimeType, item.filename, item.size, item.fileID, item.status, item.problem, item.transcript, item.transcriptStatus, item.id)
	return err
}

type spoken struct {
	direction   string
	sender      string
	senderName  *string
	subject     *string
	body        string
	at          time.Time
	attachments []string
}

func recentlySpoken(ctx context.Context, conversationID string, limit int) ([]spoken, error) {
	found, err := many(ctx, func(row database.Row) (line spoken, err error) {
		var files *string
		if err = row.Scan(&line.direction, &line.sender, &line.senderName, &line.subject, &line.body, &line.at, &files); err == nil && files != nil {
			line.attachments = slices.DeleteFunc(strings.Split(*files, "\n"), func(name string) bool { return strings.TrimSpace(name) == "" })
		}
		return line, err
	}, database.NewStatement("SELECT m.direction, m.sender, m.sender_name, m.subject, m.body, m.created_at, (SELECT GROUP_CONCAT(COALESCE(a.filename, a.kind) ORDER BY a.created_at SEPARATOR '\\n') "+
		"FROM messaging_attachments a WHERE a.message_id = m.id) FROM messaging_messages m WHERE m.conversation_id = ? AND m.message_type NOT IN ('auto_reply', 'bounce') "+
		"ORDER BY m.created_at DESC, m.id DESC LIMIT ?", conversationID, limit))
	slices.Reverse(found)
	return found, err
}
