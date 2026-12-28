package messaging

import (
	"context"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/crm"
	"aphel/contracts/messaging"
	"aphel/database"
	"aphel/redaction"
)

const (
	conversationColumns = "SELECT id, channel_id, peer, peer_name, subject, status, assignee_user_id, handler, unread_count, last_message_at, last_inbound_at, last_message_preview, " +
		"last_message_direction, created_at, (SELECT JSON_ARRAYAGG(JSON_OBJECT('type', l.record_type, 'id', l.record_id)) FROM messaging_conversation_links l " +
		"WHERE l.conversation_id = messaging_conversations.id) AS links"
	fromConversations = " FROM messaging_conversations WHERE "
	receivedIn        = "COALESCE((SELECT m.channel_id FROM messaging_messages m WHERE m.conversation_id = c.id AND m.direction = 'in' ORDER BY m.created_at, m.id LIMIT 1), c.channel_id)"
	mostSpoken        = 20
)

type storedLink struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

func scanConversation(row database.Row) (*conversation, error) {
	found, links := new(conversation), database.Stored[[]storedLink]{}
	err := row.Scan(&found.id, &found.channelID, &found.peer, &found.peerName, &found.subject, &found.status, &found.assignee, &found.handler, &found.unread,
		&found.lastMessageAt, &found.lastInboundAt, &found.preview, &found.direction, &found.createdAt, &links)
	for _, link := range links.Value {
		found.links = append(found.links, change.Ref{Type: link.Type, ID: link.ID})
	}
	return found, err
}

func storedConversation(ctx context.Context, id string) (*conversation, error) {
	return one(ctx, scanConversation, conversationColumns+fromConversations+"id = ?", id)
}

func lockedConversation(ctx context.Context, tx *database.Tx, id string) (*conversation, error) {
	found, err := database.First(ctx, tx, scanConversation, conversationColumns+fromConversations+"id = ? FOR UPDATE", id)
	if err != nil || found == nil {
		return nil, err
	}
	return *found, nil
}

func latestWith(ctx context.Context, channelID string, peers ...string) (*conversation, error) {
	found, err := many(ctx, scanConversation, database.NewStatement(conversationColumns+fromConversations+"channel_id = ? AND peer IN ", channelID).AddList(peers).
		Add(" ORDER BY last_message_at DESC, id DESC LIMIT 1"))
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return found[0], nil
}

func conversationAnswering(ctx context.Context, channelID string, externalIDs []string) (*conversation, error) {
	if len(externalIDs) == 0 {
		return nil, nil
	}
	found, err := many(ctx, scanConversation, database.NewStatement(conversationColumns+fromConversations+
		"id = (SELECT m.conversation_id FROM messaging_messages m WHERE m.channel_id = ? AND m.external_id IN ", channelID).AddList(externalIDs).
		Add(" ORDER BY m.created_at DESC LIMIT 1)"))
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return found[0], nil
}

func insertConversation(ctx context.Context, tx *database.Tx, added *conversation) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO messaging_conversations (id, channel_id, peer, peer_name, subject, status, assignee_user_id, handler, unread_count, last_message_at, "+
		"last_inbound_at, last_message_preview, last_message_direction, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		added.id, added.channelID, added.peer, added.peerName, added.subject, added.status, added.assignee, added.handler, added.unread, added.lastMessageAt,
		added.lastInboundAt, added.preview, added.direction, added.createdAt)
	return err
}

func saveConversation(ctx context.Context, tx *database.Tx, saved *conversation) error {
	_, err := database.Exec(ctx, tx, "UPDATE messaging_conversations SET peer_name = ?, subject = ?, status = ?, assignee_user_id = ?, handler = ?, unread_count = ?, last_message_at = ?, "+
		"last_inbound_at = ?, last_message_preview = ?, last_message_direction = ? WHERE id = ?", saved.peerName, saved.subject, saved.status, saved.assignee, saved.handler,
		saved.unread, saved.lastMessageAt, saved.lastInboundAt, saved.preview, saved.direction, saved.id)
	return err
}

func moveConversation(ctx context.Context, tx *database.Tx, moved *conversation) error {
	_, err := database.Exec(ctx, tx, "UPDATE messaging_conversations SET channel_id = ?, assignee_user_id = ? WHERE id = ?", moved.channelID, moved.assignee, moved.id)
	return err
}

func markRead(ctx context.Context, id string) error {
	_, err := apply(ctx, "UPDATE messaging_conversations SET unread_count = 0 WHERE id = ?", id)
	return err
}

func addLink(ctx context.Context, tx *database.Tx, conversationID string, subject change.Ref) (bool, error) {
	added, err := database.Exec(ctx, tx, "INSERT IGNORE INTO messaging_conversation_links (conversation_id, record_type, record_id) VALUES (?, ?, ?)", conversationID, subject.Type, subject.ID)
	return added > 0, err
}

func removeLink(ctx context.Context, tx *database.Tx, conversationID string, subject change.Ref) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM messaging_conversation_links WHERE conversation_id = ? AND record_type = ? AND record_id = ?", conversationID, subject.Type, subject.ID)
	return err
}

func forgetRecord(ctx context.Context, tx *database.Tx, subject change.Ref) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM messaging_conversation_links WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID)
	return err
}

func latestLinked(ctx context.Context, subject change.Ref) (string, error) {
	return one(ctx, database.Value[string], "SELECT c.id FROM messaging_conversations c JOIN messaging_conversation_links l ON l.conversation_id = c.id "+
		"WHERE l.record_type = ? AND l.record_id = ? ORDER BY c.last_message_at DESC, c.id DESC LIMIT 1", subject.Type, subject.ID)
}

func firstChannelOf(ctx context.Context, conversationID string) (string, error) {
	return one(ctx, database.Value[string], "SELECT "+receivedIn+" FROM messaging_conversations c WHERE c.id = ?", conversationID)
}

type mailbox struct {
	subject        change.Ref
	conversationID string
	receivedIn     string
	channelID      string
}

func mailboxesOf(ctx context.Context, subjects []change.Ref) ([]mailbox, error) {
	if len(subjects) == 0 {
		return nil, nil
	}
	statement := database.NewStatement("SELECT l.record_type, l.record_id, c.id, " + receivedIn + ", c.channel_id FROM messaging_conversation_links l " +
		"JOIN messaging_conversations c ON c.id = l.conversation_id WHERE ")
	redaction.AddRefs(statement, "l.record_type", "l.record_id", subjects)
	return many(ctx, func(row database.Row) (found mailbox, err error) {
		return found, row.Scan(&found.subject.Type, &found.subject.ID, &found.conversationID, &found.receivedIn, &found.channelID)
	}, statement.Add(" ORDER BY l.created_at, c.id"))
}

func (r *reach) restrict(s *database.Statement) {
	if r.everything {
		return
	}
	s.Add(" AND (assignee_user_id = ?", r.userID)
	if len(r.teams) > 0 {
		s.Add(" OR channel_id IN (SELECT ct.channel_id FROM messaging_channel_teams ct WHERE ct.team_id IN ").AddList(r.teams).Add(")")
	}
	s.Add(")")
}

func hideSenders(s *database.Statement, rules *messaging.SenderRules) {
	var domains, addresses, allowed []string
	for _, pattern := range rules.Blocked {
		if strings.HasPrefix(pattern, "@") {
			domains = append(domains, pattern)
		} else {
			addresses = append(addresses, pattern)
		}
	}
	for _, pattern := range rules.Allowed {
		if !strings.HasPrefix(pattern, "@") {
			allowed = append(allowed, pattern)
		}
	}
	if len(addresses) > 0 {
		s.Add(" AND LOWER(peer) NOT IN ").AddList(addresses)
	}
	if len(domains) == 0 {
		return
	}
	s.Add(" AND NOT (peer LIKE '%@%' AND CONCAT('@', SUBSTRING_INDEX(LOWER(peer), '@', -1)) IN ").AddList(domains)
	if len(allowed) > 0 {
		s.Add(" AND LOWER(peer) NOT IN ").AddList(allowed)
	}
	s.Add(")")
}

func (f *filter) where() *database.Statement {
	s := database.NewStatement(fromConversations + "1 = 1")
	if f.channelID != "" {
		s.Add(" AND channel_id = ?", f.channelID)
	}
	if f.status != "" {
		s.Add(" AND status = ?", f.status)
	}
	switch f.assignee {
	case "":
	case unassigned:
		s.Add(" AND assignee_user_id IS NULL")
	default:
		s.Add(" AND assignee_user_id = ?", f.assignee)
	}
	if f.linked != nil {
		s.Add(" AND EXISTS (SELECT 1 FROM messaging_conversation_links l WHERE l.conversation_id = messaging_conversations.id AND l.record_type = ? AND l.record_id = ?)",
			f.linked.Type, f.linked.ID)
	}
	if f.unread {
		s.Add(" AND unread_count > 0")
	}
	f.reach.restrict(s)
	hideSenders(s, &f.hidden)
	if f.search != "" {
		s.Add(" AND (").AddLike("peer", f.search).Add(" OR ").AddLike("peer_name", f.search).Add(" OR ").AddLike("subject", f.search).Add(" OR ").
			AddLike("last_message_preview", f.search).Add(")")
	}
	return s
}

func listStored(ctx context.Context, wanted *filter, offset, limit int) (found []*conversation, total int, err error) {
	totals, err := many(ctx, database.Value[int], database.NewStatement("SELECT COUNT(*)").Append(wanted.where()))
	if err != nil {
		return nil, 0, err
	}
	found, err = many(ctx, scanConversation, database.NewStatement(conversationColumns).Append(wanted.where()).Add(" ORDER BY last_message_at DESC, id DESC LIMIT ? OFFSET ?", limit, offset))
	return found, totals[0], err
}

func deliveredTo(ctx context.Context, subject change.Ref, contactID string, since time.Time) ([]messaging.SentReply, error) {
	found, err := many(ctx, func(row database.Row) (found messaging.SentReply, err error) {
		return found, row.Scan(&found.Body, &found.At)
	},
		database.NewStatement("SELECT m.body, m.created_at FROM messaging_messages m JOIN messaging_conversation_links l ON l.conversation_id = m.conversation_id "+
			"JOIN messaging_conversation_links p ON p.conversation_id = m.conversation_id AND p.record_type = ? "+
			"WHERE l.record_type = ? AND l.record_id = ? AND p.record_id = ? AND m.direction = 'out' AND m.status IN ('sent', 'delivered', 'read') "+
			"AND m.message_type NOT IN ('auto_reply', 'bounce') AND m.created_at >= ? ORDER BY m.created_at DESC LIMIT ?",
			crm.Contact, subject.Type, subject.ID, contactID, since, mostSpoken))
	slices.Reverse(found)
	return found, err
}

func reachByMailbox(s *database.Statement, kind, recordKey string, visible access.Visibility) {
	s.Add("EXISTS (SELECT 1 FROM messaging_conversation_links tl JOIN messaging_conversations tc ON tc.id = tl.conversation_id WHERE tl.record_id = "+recordKey+
		" AND tl.record_type = ? AND (tc.assignee_user_id = ?", kind, visible.UserID)
	if len(visible.TeamIDs) > 0 {
		s.Add(" OR tc.channel_id IN (SELECT ct.channel_id FROM messaging_channel_teams ct WHERE ct.team_id IN ").AddList(visible.TeamIDs).Add(")")
	}
	s.Add("))")
}

func onlyReachable(s *database.Statement, allowed *reach) {
	s.Add(" AND (NOT (e.event_type LIKE 'message.%' OR e.event_type LIKE 'conversation.%') OR EXISTS (SELECT 1 FROM messaging_conversations " +
		"WHERE messaging_conversations.id = JSON_UNQUOTE(JSON_EXTRACT(e.payload, '$.conversation_id'))")
	allowed.restrict(s)
	s.Add("))")
}
