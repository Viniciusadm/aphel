package messaging

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/database"
)

const selectChannel = "SELECT id, kind, name, config, is_active, status, last_error, last_checked_at, last_polled_at, imap_uid_validity, imap_last_uid, acting_user_id, notices, " +
	"created_by, created_at, updated_at FROM messaging_channels"

func scanChannel(row database.Row) (*channel, error) {
	found, config, notices := new(channel), database.Stored[any]{}, database.Stored[Notices]{}
	err := row.Scan(&found.id, &found.kind, &found.name, &config, &found.active, &found.status, &found.lastError, &found.checkedAt, &found.polledAt,
		&found.fetched.Validity, &found.fetched.LastUID, &found.actingUser, &notices, &found.createdBy, &found.createdAt, &found.updatedAt)
	found.config, _ = config.Value.(map[string]any)
	found.notices = notices.Value
	return found, err
}

func storedChannels(ctx context.Context) ([]*channel, error) {
	return many(ctx, scanChannel, database.NewStatement(selectChannel+" ORDER BY name, id"))
}

func storedChannel(ctx context.Context, id string) (*channel, error) {
	return one(ctx, scanChannel, selectChannel+" WHERE id = ?", id)
}

func pollingChannels(ctx context.Context) ([]string, error) {
	return many(ctx, database.Value[string], database.NewStatement("SELECT id FROM messaging_channels WHERE kind = 'email' AND is_active = 1"))
}

func storedNoticeChannels(ctx context.Context) ([]*channel, error) {
	return many(ctx, scanChannel, database.NewStatement(selectChannel+" WHERE is_active = 1 AND JSON_EXTRACT(notices, '$.enabled') = TRUE ORDER BY name, id"))
}

func countChannels(ctx context.Context) (int, error) {
	return one(ctx, database.Value[int], "SELECT COUNT(*) FROM messaging_channels")
}

func saveChannel(ctx context.Context, tx *database.Tx, saved *channel, added bool) error {
	config, err := database.JSON(saved.config)
	if err != nil {
		return err
	}
	notices, err := database.JSON(saved.notices)
	if err != nil {
		return err
	}
	if added {
		_, err = database.Exec(ctx, tx, "INSERT INTO messaging_channels (id, kind, name, config, is_active, status, acting_user_id, notices, created_by, created_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)", saved.id, saved.kind, saved.name, config, saved.active, saved.status, saved.actingUser, notices, saved.createdBy,
			saved.createdAt, saved.updatedAt)
		return err
	}
	_, err = database.Exec(ctx, tx, "UPDATE messaging_channels SET name = ?, config = ?, is_active = ?, status = ?, last_error = ?, acting_user_id = ?, notices = ?, "+
		"imap_uid_validity = ?, imap_last_uid = ?, updated_at = ? WHERE id = ?", saved.name, config, saved.active, saved.status, saved.lastError, saved.actingUser, notices,
		saved.fetched.Validity, saved.fetched.LastUID, saved.updatedAt, saved.id)
	return err
}

func deleteChannel(ctx context.Context, tx *database.Tx, id string) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM messaging_ingest_locks WHERE channel_id = ?", id); err != nil {
		return err
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM messaging_channels WHERE id = ?", id)
	return err
}

func channelInUse(ctx context.Context, id string) (bool, error) {
	found, err := one(ctx, database.Value[int], "SELECT EXISTS(SELECT 1 FROM messaging_conversations WHERE channel_id = ?) OR EXISTS(SELECT 1 FROM messaging_messages WHERE channel_id = ?)", id, id)
	return found == 1, err
}

func statusAfter(problem *string) string {
	if problem != nil {
		return statusError
	}
	return statusActive
}

func recordCheck(ctx context.Context, id string, problem *string) error {
	_, err := apply(ctx, "UPDATE messaging_channels SET status = ?, last_error = ?, last_checked_at = ? WHERE id = ?", statusAfter(problem), problem, clock.Now(), id)
	return err
}

func recordPoll(ctx context.Context, id string, problem *string) error {
	_, err := apply(ctx, "UPDATE messaging_channels SET status = ?, last_error = ?, last_polled_at = ? WHERE id = ?", statusAfter(problem), problem, clock.Now(), id)
	return err
}

func recordProblem(ctx context.Context, id, problem string) error {
	_, err := apply(ctx, "UPDATE messaging_channels SET last_error = ? WHERE id = ?", problem, id)
	return err
}

func saveFetched(ctx context.Context, id string, reached messaging.FetchState) error {
	_, err := apply(ctx, "UPDATE messaging_channels SET imap_uid_validity = ?, imap_last_uid = ? WHERE id = ?", reached.Validity, reached.LastUID, id)
	return err
}

func lockChannel(ctx context.Context, tx *database.Tx, id string) error {
	if _, err := database.Exec(ctx, tx, "INSERT IGNORE INTO messaging_ingest_locks (channel_id) VALUES (?)", id); err != nil {
		return err
	}
	_, err := database.First(ctx, tx, database.Value[string], "SELECT channel_id FROM messaging_ingest_locks WHERE channel_id = ? FOR UPDATE", id)
	return err
}

func activeUserWithEmail(ctx context.Context, email string) (string, error) {
	return one(ctx, database.Value[string], "SELECT id FROM users WHERE email = ? AND status = 'active'", email)
}

type channelTeam struct{ channelID, teamID string }

func scanChannelTeam(row database.Row) (found channelTeam, err error) {
	return found, row.Scan(&found.channelID, &found.teamID)
}

func teamsByChannel(ctx context.Context, ids ...string) (map[string][]string, error) {
	statement := database.NewStatement("SELECT ct.channel_id, ct.team_id FROM messaging_channel_teams ct JOIN teams t ON t.id = ct.team_id")
	if len(ids) > 0 {
		statement.Add(" WHERE ct.channel_id IN ").AddList(ids)
	}
	found, err := many(ctx, scanChannelTeam, statement.Add(" ORDER BY ct.channel_id, ct.is_main DESC, t.name, t.id"))
	teams := map[string][]string{}
	for _, member := range found {
		teams[member.channelID] = append(teams[member.channelID], member.teamID)
	}
	return teams, err
}

func countTeams(ctx context.Context, ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	found, err := many(ctx, database.Value[string], database.NewStatement("SELECT id FROM teams WHERE id IN ").AddList(ids))
	return len(found), err
}

func membersOfTeam(ctx context.Context, id string) ([]string, error) {
	return many(ctx, database.Value[string], database.NewStatement("SELECT user_id FROM team_memberships WHERE team_id = ? ORDER BY user_id", id))
}

func saveTeams(ctx context.Context, tx *database.Tx, channelID string, teams []string) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM messaging_channel_teams WHERE channel_id = ?", channelID); err != nil || len(teams) == 0 {
		return err
	}
	statement := database.NewStatement("INSERT INTO messaging_channel_teams (channel_id, team_id, is_main) VALUES ")
	for index, team := range teams {
		if index > 0 {
			statement.Add(", ")
		}
		statement.Add("(?, ?, ?)", channelID, team, index == 0)
	}
	_, err := database.Run(ctx, tx, statement)
	return err
}

type transfer struct {
	id               string
	conversationID   string
	from             string
	to               string
	previousAssignee *string
	reason           *string
	movedBy          *string
	movedAt          time.Time
}

func insertTransfer(ctx context.Context, tx *database.Tx, moved *transfer) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO messaging_transfers (id, conversation_id, from_channel_id, to_channel_id, previous_assignee_id, reason, moved_by, moved_at) "+
		"VALUES (?, ?, ?, ?, ?, ?, ?, ?)", moved.id, moved.conversationID, moved.from, moved.to, moved.previousAssignee, moved.reason, moved.movedBy, moved.movedAt)
	return err
}

func latestTransfer(ctx context.Context, conversationID string) (*transfer, error) {
	return one(ctx, func(row database.Row) (*transfer, error) {
		found := new(transfer)
		return found, row.Scan(&found.id, &found.conversationID, &found.from, &found.to, &found.previousAssignee, &found.reason, &found.movedBy, &found.movedAt)
	}, "SELECT id, conversation_id, from_channel_id, to_channel_id, previous_assignee_id, reason, moved_by, moved_at FROM messaging_transfers "+
		"WHERE conversation_id = ? AND undone_at IS NULL ORDER BY moved_at DESC, id DESC LIMIT 1", conversationID)
}

func markUndone(ctx context.Context, tx *database.Tx, moved *transfer, at time.Time) (bool, error) {
	answered, err := database.Exists(ctx, tx, "SELECT 1 FROM messaging_messages WHERE conversation_id = ? AND direction = 'out' AND created_at >= ?", moved.conversationID, moved.movedAt)
	if err != nil || answered {
		return false, err
	}
	undone, err := database.Exec(ctx, tx, "UPDATE messaging_transfers SET undone_at = ? WHERE id = ? AND undone_at IS NULL", at, moved.id)
	return undone == 1, err
}
