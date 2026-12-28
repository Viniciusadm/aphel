package duplicates

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/payload"
	"aphel/record"
	"aphel/tenant"
)

const (
	noText       = "CAST(NULL AS CHAR)"
	mostProbable = 200
)

func (k *kind) from(s *database.Statement) *database.Statement {
	s.Add(" FROM " + database.Quote(k.Table) + " r WHERE " + database.Column("r", k.DeletedColumn) + " IS NULL")
	k.Parted(s, "r")
	return s
}

func (k *kind) columns() string {
	switch k.family {
	case contact:
		return "r.id, r.full_name AS name, r.email, r.phone, r.mobile, r.company_id, " + noText + " AS domain"
	case company:
		return "r.id, r.name AS name, r.email, r.phone, " + noText + " AS mobile, " + noText + " AS company_id, r.domain"
	}
	columns := "r.id, " + database.Column("r", k.titleColumn()) + " AS name"
	for _, name := range []string{"email", "phone", "mobile", "company_id", "domain"} {
		columns += ", " + noText + " AS " + name
	}
	for index, alias := range k.identifiers() {
		columns += ", CAST(" + database.Column("r", alias.Column) + " AS CHAR) AS ident_" + strconv.Itoa(index)
	}
	return columns
}

func (k *kind) scan(row database.Row, more ...any) (*fingerprint, error) {
	var name, email, phone, mobile, company, domain *string
	found := &fingerprint{}
	aliases := k.identifiers()
	values := make([]*string, len(aliases))
	targets := []any{&found.id, &name, &email, &phone, &mobile, &company, &domain}
	for index := range values {
		targets = append(targets, &values[index])
	}
	if err := row.Scan(append(targets, more...)...); err != nil {
		return nil, err
	}
	for target, value := range map[*string]*string{&found.name: name, &found.email: email, &found.company: company, &found.domain: domain} {
		if value != nil {
			*target = *value
		}
	}
	for _, number := range []*string{phone, mobile} {
		if number != nil {
			found.phones = append(found.phones, *number)
		}
	}
	for index, value := range values {
		if known := normalizeIdentifier(trimmed(value), aliases[index].As); known != "" {
			found.identifiers = append(found.identifiers, aliases[index].Column+":"+known)
		}
	}
	return found, nil
}

func selectOn[T any](ctx context.Context, scan func(database.Row) (T, error), s *database.Statement) ([]T, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, scan, s)
}

func (k *kind) fingerprints(ctx context.Context, ids []string) ([]*fingerprint, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	s := k.from(database.NewStatement("SELECT " + k.columns())).Add(" AND r.id IN ").AddList(ids)
	return selectOn(ctx, func(row database.Row) (*fingerprint, error) { return k.scan(row) }, s)
}

func (k *kind) count(ctx context.Context) (int, error) {
	found, err := selectOn(ctx, database.Value[int], k.from(database.NewStatement("SELECT COUNT(*)")))
	if err != nil || len(found) == 0 {
		return 0, err
	}
	return found[0], nil
}

type keyed struct {
	key []byte
	*fingerprint
}

func present(column string) string { return column + " IS NOT NULL AND TRIM(" + column + ") <> ''" }

func (k *kind) sources(one *pass) [][2]string {
	title := database.Column("r", k.titleColumn())
	switch one.key {
	case firmAndName:
		return [][2]string{{"CONCAT(r.company_id, '|', LOWER(TRIM(COALESCE(" + title + ", ''))))", "r.company_id IS NOT NULL"}}
	case wholeTitle:
		return [][2]string{{"LOWER(TRIM(" + title + "))", present(title)}}
	}
	found := make([][2]string, len(one.columns))
	for index, name := range one.columns {
		column := database.Column("r", name)
		found[index] = [2]string{"TRIM(" + column + ")", present(column)}
		if one.key == loweredColumns {
			found[index][0] = "LOWER(" + found[index][0] + ")"
		}
	}
	return found
}

func (k *kind) page(ctx context.Context, one *pass, after *keyed) ([]keyed, error) {
	s := database.NewStatement("SELECT * FROM (")
	for index, source := range k.sources(one) {
		if index > 0 {
			s.Add(" UNION ALL ")
		}
		k.from(s.Add("SELECT " + k.columns() + ", CAST(" + source[0] + " AS BINARY) AS scan_key")).Add(" AND " + source[1])
	}
	s.Add(") s WHERE TRUE")
	if after != nil {
		s.Add(" AND (s.scan_key > ? OR (s.scan_key = ? AND s.id > ?))", after.key, after.key, after.id)
	}
	return selectOn(ctx, func(row database.Row) (found keyed, err error) {
		found.fingerprint, err = k.scan(row, &found.key)
		return found, err
	}, s.Add(" ORDER BY s.scan_key, s.id LIMIT ?", scanBatch))
}

func (k *kind) probable(ctx context.Context, wanted *fingerprint, rules []rule, restrict func(*database.Statement)) ([]*fingerprint, error) {
	s := k.from(database.NewStatement("SELECT "+k.columns())).Add(" AND r.id <> ? AND (1 = 0", wanted.id)
	conditions := 0
	add := func(text string, value any) {
		conditions++
		if list, several := value.([]string); several {
			s.Add(" OR " + text + " IN ").AddList(list)
			return
		}
		s.Add(" OR "+text, value)
	}
	for _, one := range rules {
		k.condition(add, one, wanted)
	}
	if conditions == 0 {
		return nil, nil
	}
	s.Add(")")
	if restrict != nil {
		restrict(s)
	}
	return selectOn(ctx, func(row database.Row) (*fingerprint, error) { return k.scan(row) }, s.Add(" ORDER BY r.id LIMIT ?", mostProbable))
}

func (k *kind) condition(add func(string, any), one rule, wanted *fingerprint) {
	switch one {
	case byEmail:
		if wanted.email != "" {
			add("r.email = ?", strings.ToLower(wanted.email))
		}
	case byPhone:
		if len(wanted.phones) > 0 {
			for _, column := range k.phoneColumns() {
				add(database.Column("r", column), wanted.phones)
			}
		}
	case byNameAndFirm:
		if wanted.company != "" {
			add("r.company_id = ?", wanted.company)
		}
	case byDomain:
		if wanted.domain != "" {
			add("r.domain = ?", strings.ToLower(wanted.domain))
		}
	case byName:
		first, _, _ := strings.Cut(k.comparable(wanted.name), " ")
		if letters := []rune(first); len(letters) >= 2 {
			add(database.Column("r", k.titleColumn())+" LIKE ?", string(letters[:min(3, len(letters))])+"%")
		}
	case byIdentifier:
		for _, identifier := range wanted.identifiers {
			name, value, _ := strings.Cut(identifier, ":")
			for _, alias := range k.identifiers() {
				if alias.Column != name {
					continue
				}
				expression := "TRIM(" + database.Column("r", name) + ")"
				if alias.As != record.Exact {
					expression = "LOWER(" + expression + ")"
				}
				add(expression+" = ?", value)
				break
			}
		}
	}
}

func (k *kind) visible(ctx context.Context, permission access.Permission, ids []string, deleted bool) ([]string, error) {
	scope, visible, err := seen(ctx, permission)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	s := database.NewStatement("SELECT r.id FROM " + database.Quote(k.Table) + " r WHERE r.id IN ").AddList(ids)
	if !deleted {
		s.Add(" AND " + database.Column("r", k.DeletedColumn) + " IS NULL")
	}
	k.Restrict(s, scope, visible, "r")
	return selectOn(ctx, database.Value[string], s)
}

func (k *kind) storedRules(ctx context.Context) (map[rule]bool, error) {
	stored := map[rule]bool{}
	_, err := selectOn(ctx, func(row database.Row) (none struct{}, err error) {
		var key rule
		var enabled bool
		err = row.Scan(&key, &enabled)
		stored[key] = enabled
		return none, err
	}, database.NewStatement("SELECT rule_key, is_enabled FROM duplicate_rules WHERE record_type = ?", k.Type))
	return stored, err
}

func saveRule(ctx context.Context, tx *database.Tx, kind string, known setting) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO duplicate_rules (record_type, rule_key, is_enabled) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE is_enabled = VALUES(is_enabled)", kind, known.Rule, known.Enabled)
	return err
}

type scanStatus struct {
	Status      string        `json:"status"`
	RequestedAt clock.Moment  `json:"requested_at"`
	StartedAt   *clock.Moment `json:"started_at"`
	FinishedAt  *clock.Moment `json:"finished_at"`
	Records     int64         `json:"records"`
	Candidates  int64         `json:"candidates"`
}

func readStatus(ctx context.Context) (*scanStatus, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found scanStatus, err error) {
		return found, row.Scan(&found.Status, &found.RequestedAt, &found.StartedAt, &found.FinishedAt, &found.Records, &found.Candidates)
	}, "SELECT status, requested_at, started_at, finished_at, records, candidates FROM duplicate_scan_status WHERE id = 1")
}

func markQueued(ctx context.Context, tx *database.Tx, user string) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO duplicate_scan_status (id, status, requested_by, requested_at) VALUES (1, 'queued', ?, CURRENT_TIMESTAMP(6)) "+
		"ON DUPLICATE KEY UPDATE status = IF(status IN ('queued', 'running'), status, 'queued'), "+
		"requested_by = IF(status IN ('queued', 'running'), requested_by, VALUES(requested_by)), "+
		"requested_at = IF(status IN ('queued', 'running'), requested_at, CURRENT_TIMESTAMP(6))", user)
	return err
}

func markRunning(ctx context.Context) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "INSERT INTO duplicate_scan_status (id, status, started_at) VALUES (1, 'running', CURRENT_TIMESTAMP(6)) "+
		"ON DUPLICATE KEY UPDATE status = 'running', started_at = CURRENT_TIMESTAMP(6), finished_at = NULL")
	return err
}

func markFinished(ctx context.Context, status string, done scanned) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE duplicate_scan_status SET status = ?, finished_at = CURRENT_TIMESTAMP(6), records = ?, candidates = ? WHERE id = 1",
		status, min(done.records, math.MaxUint32), min(done.candidates, math.MaxUint32))
	return err
}

func (k *kind) upsert(ctx context.Context, tx *database.Tx, matches []match, at time.Time) error {
	if len(matches) == 0 {
		return nil
	}
	s := database.NewStatement("INSERT INTO duplicate_candidates (id, record_type, record_id, duplicate_id, rules, status, detected_at) VALUES ")
	for index, found := range matches {
		if index > 0 {
			s.Add(", ")
		}
		rules, err := payload.Encode(found.rules)
		if err != nil {
			return err
		}
		s.Add("(?, ?, ?, ?, ?, ?, ?)", clock.NewID(), k.Type, found.record, found.duplicate, string(rules), pending, at)
	}
	_, err := database.Run(ctx, tx, s.Add(" ON DUPLICATE KEY UPDATE rules = IF(status = 'pending', VALUES(rules), rules)"))
	return err
}

func resolveMerged(ctx context.Context, tx *database.Tx, kind, merged, survivor, user string, at time.Time) error {
	known := ordered(merged, survivor)
	if _, err := database.Exec(ctx, tx, "UPDATE duplicate_candidates SET status = 'merged', resolved_by = ?, resolved_at = ? WHERE record_type = ? AND record_id = ? AND duplicate_id = ?",
		user, at, kind, known.record, known.duplicate); err != nil {
		return err
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM duplicate_candidates WHERE record_type = ? AND status = 'pending' AND (record_id = ? OR duplicate_id = ?)", kind, merged, merged)
	return err
}

func recordMerge(ctx context.Context, tx *database.Tx, kind, merged, survivor, user string, at time.Time) error {
	if _, err := database.Exec(ctx, tx, "UPDATE record_merges SET survivor_id = ? WHERE record_type = ? AND survivor_id = ?", survivor, kind, merged); err != nil {
		return err
	}
	_, err := database.Exec(ctx, tx, "INSERT INTO record_merges (record_type, merged_id, survivor_id, merged_by, merged_at) "+
		"SELECT ?, ?, ?, u.id, ? FROM (SELECT 1) one LEFT JOIN users u ON u.id = ? "+
		"ON DUPLICATE KEY UPDATE survivor_id = VALUES(survivor_id), merged_by = VALUES(merged_by), merged_at = VALUES(merged_at)", kind, merged, survivor, at, user)
	return err
}

func mergedInto(ctx context.Context, kind, id string) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	found, err := database.First(ctx, db, database.Value[string], "SELECT survivor_id FROM record_merges WHERE record_type = ? AND merged_id = ?", kind, id)
	if err != nil || found == nil {
		return "", err
	}
	return *found, nil
}

func forget(ctx context.Context, tx *database.Tx, subject change.Ref) error {
	if _, err := forgetCandidates(ctx, tx, subject); err != nil {
		return err
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM record_merges WHERE record_type = ? AND survivor_id = ?", subject.Type, subject.ID)
	return err
}

func forgetCandidates(ctx context.Context, tx *database.Tx, subject change.Ref) (int64, error) {
	return database.Exec(ctx, tx, "DELETE FROM duplicate_candidates WHERE record_type = ? AND (record_id = ? OR duplicate_id = ?)", subject.Type, subject.ID, subject.ID)
}

type mergedRecords struct{}

func (mergedRecords) Hide(s *database.Statement, entity *record.Entity, alias string) {
	s.Add(" AND NOT EXISTS (SELECT 1 FROM record_merges m WHERE m.record_type = ? AND m.merged_id = "+alias+".id)", entity.Type)
}

func mergedEvents(_ context.Context, s *database.Statement, subject change.Ref) error {
	s.Add(" OR (e.record_type = ? AND e.record_id IN (SELECT m.merged_id FROM record_merges m WHERE m.record_type = ? AND m.survivor_id = ?))", subject.Type, subject.Type, subject.ID)
	return nil
}
