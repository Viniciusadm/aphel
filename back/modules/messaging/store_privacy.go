package messaging

import (
	"context"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/privacy"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/files"
	"aphel/redaction"
	"aphel/tenant"
)

var privacySource = &privacy.Source{
	Key: "messaging", Labels: field.Localized("Conversations", "Conversas"),
	Available: func(ctx context.Context) (bool, error) {
		db, err := tenant.DB(ctx)
		if err != nil {
			return false, err
		}
		return redaction.TableExists(ctx, db, "messaging_conversations")
	},
	Search: conversationsAbout, Existing: existingConversations, Snapshot: exportConversations, Erase: eraseConversations,
	Redact: func(ctx context.Context, tx *database.Tx, wanted *redaction.Redaction) (int, error) {
		bodies, err := wanted.Rewrite(ctx, tx, "messaging_messages", "body")
		if err != nil {
			return 0, err
		}
		transcripts, err := wanted.Rewrite(ctx, tx, "messaging_attachments", "transcript")
		return bodies + transcripts, err
	},
}

func linkedTo(s *database.Statement, subjects []change.Ref) *database.Statement {
	redaction.AddRefs(s.Add("EXISTS (SELECT 1 FROM messaging_conversation_links l WHERE l.conversation_id = c.id AND "), "l.record_type", "l.record_id", subjects)
	return s.Add(")")
}

func selected(s *database.Statement, subjects []change.Ref, ids []string) *database.Statement {
	s.Add("(FALSE")
	if len(ids) > 0 {
		s.Add(" OR c.id IN ").AddList(ids)
	}
	if len(subjects) > 0 {
		linkedTo(s.Add(" OR "), subjects)
	}
	return s.Add(")")
}

func conversationIDs(ctx context.Context, written []string) ([]string, error) {
	if err := access.Require(ctx, access.PrivacyManage); err != nil {
		return nil, err
	}
	ids := make([]string, len(written))
	for index, text := range written {
		id, valid := clock.ParseID(text)
		if !valid {
			return nil, fault.New(fault.Validation, "", "invalid conversation privacy target")
		}
		ids[index] = id
	}
	return ids, nil
}

func conversationsAbout(ctx context.Context, subject *redaction.Subject, related []change.Ref, limit int) ([]privacy.Item, error) {
	if err := access.Require(ctx, access.PrivacyManage); err != nil {
		return nil, err
	}
	statement := database.NewStatement("SELECT c.id, c.peer, c.peer_name, c.last_message_preview, c.last_message_at FROM messaging_conversations c WHERE (")
	subject.AddMatch(statement, "c.peer")
	subject.AddMatch(statement.Add(" OR "), "c.peer_name")
	if len(related) > 0 {
		linkedTo(statement.Add(" OR "), related)
	}
	return many(ctx, func(row database.Row) (found privacy.Item, err error) {
		var peer string
		var name *string
		var at time.Time
		if err = row.Scan(&found.Target.ID, &peer, &name, &found.Excerpt, &at); err != nil {
			return found, err
		}
		if found.Target.Source, found.Title, found.Reason = "messaging", peer, "conversation"; name != nil {
			found.Title = *name
		}
		found.Metadata = map[string]any{"peer": peer, "last_message_at": clock.Instant{Time: at}}
		return found, nil
	}, statement.Add(") ORDER BY c.last_message_at DESC, c.id LIMIT ?", limit))
}

func existingConversations(ctx context.Context, written []string) ([]string, error) {
	ids, err := conversationIDs(ctx, written)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return many(ctx, database.Value[string], database.NewStatement("SELECT id FROM messaging_conversations WHERE id IN ").AddList(ids))
}

type exportedMessage struct {
	ConversationID string        `json:"conversation_id"`
	Peer           string        `json:"peer"`
	PeerName       *string       `json:"peer_name"`
	Direction      string        `json:"direction"`
	Subject        *string       `json:"subject"`
	Body           string        `json:"body"`
	CreatedAt      clock.Instant `json:"created_at"`
}

func exportConversations(ctx context.Context, subjects []change.Ref, written []string) (*privacy.Snapshot, error) {
	ids, err := conversationIDs(ctx, written)
	if err != nil {
		return nil, err
	}
	snapshot := &privacy.Snapshot{}
	if len(ids) == 0 && len(subjects) == 0 {
		return snapshot, nil
	}
	statement := database.NewStatement("SELECT c.id, c.peer, c.peer_name, m.direction, m.subject, m.body, m.created_at FROM messaging_conversations c " +
		"JOIN messaging_messages m ON m.conversation_id = c.id WHERE ")
	found, err := many(ctx, func(row database.Row) (line exportedMessage, err error) {
		return line, row.Scan(&line.ConversationID, &line.Peer, &line.PeerName, &line.Direction, &line.Subject, &line.Body, &line.CreatedAt.Time)
	}, selected(statement, subjects, ids).Add(" ORDER BY c.id, m.created_at, m.id"))
	for _, line := range found {
		snapshot.Data, snapshot.Identifiers = append(snapshot.Data, line), append(snapshot.Identifiers, line.Peer)
	}
	return snapshot, err
}

func eraseConversations(ctx context.Context, tx *database.Tx, request *privacy.Request) (erased privacy.Erased, err error) {
	ids, err := conversationIDs(ctx, request.Items)
	if err != nil || len(ids) == 0 && len(request.Records) == 0 {
		return erased, err
	}
	found, err := database.Select(ctx, tx, database.Value[string],
		selected(database.NewStatement("SELECT c.id FROM messaging_conversations c WHERE "), request.Records, ids).Add(" FOR UPDATE"))
	if err != nil || len(found) == 0 {
		return erased, err
	}
	kept, err := database.Select(ctx, tx, database.Value[string], database.NewStatement("SELECT a.file_id FROM messaging_attachments a "+
		"JOIN messaging_messages m ON m.id = a.message_id WHERE a.file_id IS NOT NULL AND m.conversation_id IN ").AddList(found))
	if err != nil {
		return erased, err
	}
	if _, err := database.Run(ctx, tx, database.NewStatement("DELETE FROM messaging_conversations WHERE id IN ").AddList(found)); err != nil {
		return erased, err
	}
	erased.Affected = len(found)
	return erased, files.DeleteUnreferenced(ctx, tx, kept)
}
