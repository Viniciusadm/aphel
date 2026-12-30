package booking

import (
	"context"
	"encoding/json"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/site"
	"aphel/database"
	"aphel/organization"
	"aphel/payload"
	"aphel/tenant"
	"aphel/worktime"
)

const (
	usualZone   = "America/Sao_Paulo"
	mostOptions = 200

	typesFrom    = ", owner.display_name FROM meeting_types JOIN users owner ON owner.id = meeting_types.owner_id "
	bookingsFrom = ", kind.name, host.display_name FROM meeting_bookings JOIN meeting_types kind ON kind.id = meeting_bookings.meeting_type_id " +
		"JOIN users host ON host.id = meeting_bookings.host_user_id "
	typeOwner   = "meeting_types.owner_id"
	bookingHost = "meeting_bookings.host_user_id"

	hostColumns = `SELECT u.id, u.display_name, u.email, u.locale, u.status = 'active', u.timezone, a.user_id IS NOT NULL, a.timezone, a.weekly_hours,
	COALESCE(a.min_notice_minutes, ?), a.max_per_day, COALESCE(a.buffer_before_minutes, 0), COALESCE(a.buffer_after_minutes, 0), COALESCE(a.horizon_days, ?), a.updated_at
	FROM users u LEFT JOIN booking_availability a ON a.user_id = u.id WHERE u.id IN `

	agendaInsert = `INTO booking_availability (user_id, timezone, weekly_hours, min_notice_minutes, max_per_day, buffer_before_minutes, buffer_after_minutes, horizon_days, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	agendaReplace = ` ON DUPLICATE KEY UPDATE timezone = VALUES(timezone), weekly_hours = VALUES(weekly_hours), min_notice_minutes = VALUES(min_notice_minutes),
	max_per_day = VALUES(max_per_day), buffer_before_minutes = VALUES(buffer_before_minutes), buffer_after_minutes = VALUES(buffer_after_minutes),
	horizon_days = VALUES(horizon_days), updated_at = VALUES(updated_at)`
)

func reach(s *database.Statement, column string, visible access.Visibility) *database.Statement {
	switch {
	case visible.Reach == access.Organization:
		return s
	case len(visible.TeamIDs) == 0:
		return s.Add(" AND "+column+" = ?", visible.UserID)
	}
	return s.Add(" AND ("+column+" = ? OR "+column+" IN (SELECT user_id FROM team_memberships WHERE team_id IN ", visible.UserID).AddList(visible.TeamIDs).Add("))")
}

func organizationZone(ctx context.Context) (string, *time.Location, error) {
	config, err := organization.Configuration(ctx)
	if err != nil {
		return "", nil, err
	}
	if zone, valid := clock.Zone(config.Profile.Timezone); valid {
		return config.Profile.Name, zone, nil
	}
	zone, _ := clock.Zone(usualZone)
	return config.Profile.Name, zone, nil
}

func zoneOf(written *string) *time.Location {
	if written == nil {
		return nil
	}
	zone, _ := clock.Zone(*written)
	return zone
}

func scanHost(usual *time.Location) func(database.Row) (host, error) {
	return func(row database.Row) (found host, err error) {
		var own, chosen *string
		var weekly []byte
		known := &found.agenda
		if err := row.Scan(&found.id, &found.name, &found.email, &found.locale, &found.active, &own, &known.configured, &chosen, &weekly,
			&known.notice, &known.perDay, &known.before, &known.after, &known.horizon, &known.updatedAt); err != nil {
			return found, err
		}
		known.weekly = worktime.BusinessWeek()
		if known.configured {
			var entries []worktime.WeeklyHoursEntry
			_ = json.Unmarshal(weekly, &entries)
			known.weekly = worktime.FromEntries(entries)
		}
		for _, zone := range []*time.Location{zoneOf(chosen), zoneOf(own), usual} {
			if known.zone == nil {
				known.zone = zone
			}
		}
		found.weight = 1
		return found, nil
	}
}

func findHosts(ctx context.Context, ids []string, visible access.Visibility) (map[string]*host, error) {
	found := map[string]*host{}
	if len(ids) == 0 {
		return found, nil
	}
	_, usual, err := organizationZone(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	listed, err := database.Select(ctx, db, scanHost(usual), reach(database.NewStatement(hostColumns, usualNotice, usualHorizon).AddList(ids), "u.id", visible))
	for index := range listed {
		found[listed[index].id] = &listed[index]
	}
	return found, err
}

func findHost(ctx context.Context, id string) (*host, error) {
	found, err := findHosts(ctx, []string{id}, everyone())
	if err != nil || found[id] != nil {
		return found[id], err
	}
	_, usual, err := organizationZone(ctx)
	return &host{id: id, weight: 1, agenda: agenda{zone: usual, weekly: worktime.BusinessWeek(), notice: usualNotice, horizon: usualHorizon}}, err
}

func (a *agenda) arguments(owner string, now time.Time) ([]any, error) {
	weekly, err := payload.Encode(worktime.Entries(a.weekly))
	return []any{owner, a.zone.String(), string(weekly), a.notice, a.perDay, a.before, a.after, a.horizon, now, now}, err
}

func (a *agenda) save(ctx context.Context, tx *database.Tx, owner string, now time.Time) error {
	arguments, err := a.arguments(owner, now)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "INSERT "+agendaInsert+agendaReplace, arguments...)
	return err
}

func (h *host) keepAgenda(ctx context.Context) error {
	if h.agenda.configured {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	arguments, err := h.agenda.arguments(h.id, clock.Now())
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "INSERT IGNORE "+agendaInsert, arguments...)
	return err
}

func lockAgenda(ctx context.Context, tx *database.Tx, owner string) error {
	known, err := database.First(ctx, tx, database.Value[string], "SELECT user_id FROM booking_availability WHERE user_id = ? FOR UPDATE", owner)
	if err == nil && known == nil {
		return slotUnavailable()
	}
	return err
}

func scanType(row database.Row) (found meetingType, err error) {
	return found, row.Scan(append(typeRows.Targets(&found), &found.owner)...)
}

func findType(ctx context.Context, column, value string, visible access.Visibility) (*meetingType, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.SelectFirst(ctx, db, scanType, reach(database.NewStatement("SELECT "+typeRows.Columns()+typesFrom+"WHERE meeting_types."+column+" = ?", value), typeOwner, visible))
}

func listTypes(ctx context.Context, visible access.Visibility, limit, offset int) (found []meetingType, total int, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	where := reach(database.NewStatement("WHERE TRUE"), typeOwner, visible)
	counted, err := database.SelectFirst(ctx, db, database.Value[int], database.NewStatement("SELECT COUNT(*) FROM meeting_types ").Append(where))
	if err != nil || *counted == 0 {
		return nil, 0, err
	}
	found, err = database.Select(ctx, db, scanType, database.NewStatement("SELECT "+typeRows.Columns()+typesFrom).Append(where).
		Add(" ORDER BY meeting_types.name, meeting_types.id LIMIT ? OFFSET ?", limit, offset))
	return found, *counted, err
}

func slugUsed(ctx context.Context, slug, except string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return database.Exists(ctx, db, "SELECT 1 FROM meeting_types WHERE slug = ? AND id <> ?", slug, except)
}

func activeOptions(ctx context.Context) ([]site.EmbedOption, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (option site.EmbedOption, err error) {
		return option, row.Scan(&option.Key, &option.Label)
	}, "SELECT slug, name FROM meeting_types WHERE is_active ORDER BY name, id LIMIT ?", mostOptions)
}

func forgetRule(ctx context.Context, tx *database.Tx, _, id string) error {
	_, err := database.Exec(ctx, tx, "UPDATE meeting_types SET distribution_rule_id = NULL WHERE distribution_rule_id = ?", id)
	return err
}

func bookedBy(ctx context.Context, q database.Querier, hosts []string, from, to time.Time, except, lock string) (map[string][]worktime.Span, error) {
	booked := map[string][]worktime.Span{}
	if len(hosts) == 0 {
		return booked, nil
	}
	type taken struct {
		host string
		worktime.Span
	}
	statement := database.NewStatement("SELECT host_user_id, starts_at, ends_at FROM meeting_bookings WHERE host_user_id IN ").AddList(hosts).
		Add(" AND status = 'confirmed' AND starts_at < ? AND ends_at > ?", to, from)
	if except != "" {
		statement.Add(" AND id <> ?", except)
	}
	found, err := database.Select(ctx, q, func(row database.Row) (one taken, err error) {
		return one, row.Scan(&one.host, &one.From, &one.To)
	}, statement.Add(lock))
	for _, one := range found {
		booked[one.host] = append(booked[one.host], one.Span)
	}
	return booked, err
}

func scanBooking(row database.Row) (found booking, err error) {
	return found, row.Scan(append(bookingRows.Targets(&found), &found.typeName, &found.host)...)
}

func findBooking(ctx context.Context, id string, visible access.Visibility) (*booking, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.SelectFirst(ctx, db, scanBooking,
		reach(database.NewStatement("SELECT "+bookingRows.Columns()+bookingsFrom+"WHERE meeting_bookings.id = ?", id), bookingHost, visible))
	if err == nil && found == nil {
		err = bookingNotFound()
	}
	return found, err
}

type bookingFilter struct {
	status   *status
	typeID   string
	after    *time.Time
	from, to *time.Time
	untasked bool
}

func (f *bookingFilter) where(visible access.Visibility) *database.Statement {
	where := reach(database.NewStatement("WHERE TRUE"), bookingHost, visible)
	if f.status != nil {
		where.Add(" AND meeting_bookings.status = ?", *f.status)
	}
	if f.typeID != "" {
		where.Add(" AND meeting_bookings.meeting_type_id = ?", f.typeID)
	}
	if f.after != nil {
		where.Add(" AND meeting_bookings.ends_at > ?", *f.after)
	}
	if f.from != nil {
		where.Add(" AND meeting_bookings.starts_at < ? AND meeting_bookings.ends_at > ?", *f.to, *f.from)
	}
	if f.untasked {
		where.Add(" AND meeting_bookings.activity_id IS NULL")
	}
	return where
}

func listBookings(ctx context.Context, visible access.Visibility, wanted *bookingFilter, limit, offset int) (found []booking, total int, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	where := wanted.where(visible)
	counted, err := database.SelectFirst(ctx, db, database.Value[int], database.NewStatement("SELECT COUNT(*) FROM meeting_bookings ").Append(where))
	if err != nil || *counted == 0 {
		return nil, 0, err
	}
	order := " ORDER BY meeting_bookings.starts_at DESC, meeting_bookings.id"
	if wanted.after != nil {
		order = " ORDER BY meeting_bookings.starts_at, meeting_bookings.id"
	}
	found, err = database.Select(ctx, db, scanBooking,
		database.NewStatement("SELECT "+bookingRows.Columns()+bookingsFrom).Append(where).Add(order+" LIMIT ? OFFSET ?", limit, offset))
	return found, *counted, err
}

func (b *booking) save(ctx context.Context, tx *database.Tx) error {
	changed, err := database.Exec(ctx, tx, "UPDATE meeting_bookings SET status = ?, starts_at = ?, ends_at = ?, cancel_reason = ?, canceled_at = ?, revision = ?, updated_at = ? "+
		"WHERE id = ? AND status = 'confirmed' AND revision = ?",
		b.Status, b.StartsAt, b.EndsAt, b.CancelReason, b.CanceledAt, b.Revision, b.UpdatedAt, b.ID, b.Revision-1)
	if err == nil && changed == 0 {
		return notChangeable()
	}
	return err
}

func everyone() access.Visibility { return access.Visibility{Reach: access.Organization} }
