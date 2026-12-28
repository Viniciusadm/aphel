package document_library

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/modules/document_library/reading"
	"aphel/table"
	"aphel/tenant"
)

const (
	kindsTable     = "document_types"
	documentsTable = "library_documents"
	inboxTable     = "document_inbox"
	rulesTable     = "document_owner_rules"
	gapsTable      = "library_gaps"
	downloadsTable = "library_downloads"

	statusValid    = "valid"
	statusExpired  = "expired"
	statusReplaced = "replaced"

	inboxOpen      = "open"
	inboxResolved  = "resolved"
	inboxDiscarded = "discarded"

	mostDocuments = 2000
	mostDue       = 5000
	mostPending   = 500
)

type document struct {
	ID           string      `db:"id,key" json:"id"`
	Name         string      `db:"name" json:"name"`
	KindID       string      `db:"document_type_id" json:"document_type_id"`
	RecordType   string      `db:"record_type" json:"record_type"`
	RecordID     string      `db:"record_id" json:"record_id"`
	Period       *clock.Day  `db:"period" json:"period"`
	Identifier   *string     `db:"identifier" json:"identifier"`
	IssuedOn     *clock.Day  `db:"issued_on" json:"issued_on"`
	ExpiresOn    *clock.Day  `db:"expires_on" json:"expires_on"`
	Status       string      `db:"status" json:"status"`
	FileID       string      `db:"file_id" json:"-"`
	Checksum     string      `db:"checksum" json:"-"`
	Size         int64       `db:"size" json:"size"`
	Source       string      `db:"source" json:"source"`
	SourceDetail *string     `db:"source_detail" json:"source_detail"`
	ReplacedBy   *string     `db:"replaced_by" json:"replaced_by"`
	Notes        *string     `db:"notes" json:"notes"`
	CreatedBy    *string     `db:"created_by" json:"-"`
	CreatedAt    clock.Exact `db:"created_at" json:"created_at"`
}

type pending struct {
	ID         string            `db:"id,key"`
	FileID     string            `db:"file_id"`
	FileName   string            `db:"file_name"`
	Checksum   string            `db:"checksum"`
	Source     string            `db:"source"`
	Detail     *string           `db:"source_detail"`
	Reason     string            `db:"reason"`
	Problem    *string           `db:"detail"`
	KindID     *string           `db:"document_type_id"`
	RecordType *string           `db:"record_type"`
	RecordID   *string           `db:"record_id"`
	Identifier *string           `db:"found_identifier"`
	Detected   *reading.Detected `db:"detected"`
	ExistingID *string           `db:"existing_document_id"`
	Status     string            `db:"status"`
	ResolvedID *string           `db:"resolved_document_id"`
	ResolvedBy *string           `db:"resolved_by"`
	ResolvedAt *time.Time        `db:"resolved_at"`
	CreatedAt  clock.Exact       `db:"created_at"`
}

type ownerRule struct {
	ID         string `db:"id,key"`
	Pattern    string `db:"pattern"`
	RecordType string `db:"record_type"`
	Field      string `db:"field"`
	Position   int    `db:"position"`
}

type delivery struct {
	ID         string     `db:"id,key" json:"id"`
	DocumentID string     `db:"document_id" json:"document_id"`
	RecordType string     `db:"record_type" json:"record_type"`
	RecordID   string     `db:"record_id" json:"record_id"`
	Title      *string    `json:"record_title"`
	FileName   string     `db:"file_name" json:"file_name"`
	UserID     *string    `db:"user_id" json:"user_id"`
	Customer   *string    `db:"customer_name" json:"customer_name"`
	IP         *string    `db:"ip" json:"ip"`
	At         offsetTime `db:"downloaded_at" json:"downloaded_at"`
}

type offsetTime struct{ clock.Moment }

func (o offsetTime) MarshalJSON() ([]byte, error) {
	return []byte(`"` + clock.Offset(o.Time) + `"`), nil
}

type gap struct{ record, kind string }

var (
	kindTable     = table.New[reading.Kind](kindsTable)
	documentTable = table.New[document](documentsTable)
	pendingTable  = table.New[pending](inboxTable)
	ruleTable     = table.New[ownerRule](rulesTable)
	deliveryTable = table.New[delivery](downloadsTable)
)

func everyKind(ctx context.Context) ([]reading.Kind, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return kindTable.Select(ctx, db, "ORDER BY position, name")
}

func findKind(ctx context.Context, id string) (*reading.Kind, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return kindTable.Find(ctx, db, id)
}

func keyTaken(ctx context.Context, key, except string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return database.Exists(ctx, db, "SELECT 1 FROM document_types WHERE `key` = ? AND id <> ? LIMIT 1", key, except)
}

func kindInUse(ctx context.Context, id string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return database.Exists(ctx, db, "SELECT 1 FROM library_documents WHERE document_type_id = ? LIMIT 1", id)
}

func findDocument(ctx context.Context, id string) (*document, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return documentTable.Find(ctx, db, id)
}

func documentsOf(ctx context.Context, kind, id string) ([]document, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return documentTable.Select(ctx, db, "WHERE record_type = ? AND record_id = ? ORDER BY created_at DESC, id DESC LIMIT ?", kind, id, mostDocuments)
}

func currentDocuments(ctx context.Context, tx *database.Tx, kind, id, documentKind string) ([]document, error) {
	return documentTable.Select(ctx, tx, "WHERE record_type = ? AND record_id = ? AND document_type_id = ? AND status <> ? ORDER BY created_at DESC FOR UPDATE",
		kind, id, documentKind, statusReplaced)
}

func markReplaced(ctx context.Context, tx *database.Tx, ids []string, by string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := database.Run(ctx, tx, database.NewStatement("UPDATE library_documents SET status = ?, replaced_by = ?, updated_at = CURRENT_TIMESTAMP(6) WHERE id IN ", statusReplaced, by).AddList(ids))
	return err
}

func currentFor(ctx context.Context, kind string, ids []string) ([]document, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return documentTable.Where(ctx, db, database.NewStatement("WHERE record_type = ? AND status IN (?, ?) AND record_id IN ", kind, statusValid, statusExpired).AddList(ids))
}

func dueToExpire(ctx context.Context, today clock.Day) ([]document, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return documentTable.Select(ctx, db, "WHERE status = ? AND expires_on < ? ORDER BY expires_on LIMIT ?", statusValid, today, mostDue)
}

func markExpired(ctx context.Context, tx *database.Tx, id string) (bool, error) {
	changed, err := database.Exec(ctx, tx, "UPDATE library_documents SET status = ?, updated_at = CURRENT_TIMESTAMP(6) WHERE id = ? AND status = ?", statusExpired, id, statusValid)
	return changed > 0, err
}

func dueToWarn(ctx context.Context, today clock.Day) ([]document, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return documentTable.Select(ctx, db, "WHERE status = ? AND warned_at IS NULL AND expires_on >= ? AND expires_on <= "+
		"DATE_ADD(?, INTERVAL (SELECT warn_days FROM document_types t WHERE t.id = library_documents.document_type_id) DAY) ORDER BY expires_on LIMIT ?",
		statusValid, today, today, mostDue)
}

func markWarned(ctx context.Context, tx *database.Tx, id string) (bool, error) {
	changed, err := database.Exec(ctx, tx, "UPDATE library_documents SET warned_at = CURRENT_TIMESTAMP(6) WHERE id = ? AND warned_at IS NULL", id)
	return changed > 0, err
}

func gapsOf(ctx context.Context, kind string) (map[gap]bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := database.All(ctx, db, func(row database.Row) (found gap, err error) {
		return found, row.Scan(&found.record, &found.kind)
	}, "SELECT record_id, document_type_id FROM library_gaps WHERE record_type = ?", kind)
	known := make(map[gap]bool, len(rows))
	for _, row := range rows {
		known[row] = true
	}
	return known, err
}

func insertGap(ctx context.Context, tx *database.Tx, kind string, missing gap) (bool, error) {
	changed, err := database.Exec(ctx, tx, "INSERT IGNORE INTO library_gaps (record_type, record_id, document_type_id) VALUES (?, ?, ?)", kind, missing.record, missing.kind)
	return changed > 0, err
}

func deleteGap(ctx context.Context, kind string, filled gap) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "DELETE FROM library_gaps WHERE record_type = ? AND record_id = ? AND document_type_id = ?", kind, filled.record, filled.kind)
	return err
}

func openPending(ctx context.Context) ([]pending, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return pendingTable.Select(ctx, db, "WHERE status = ? ORDER BY created_at DESC LIMIT ?", inboxOpen, mostPending)
}

func countPending(ctx context.Context) (*int64, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, database.Value[int64], "SELECT COUNT(*) FROM document_inbox WHERE status = ?", inboxOpen)
}

func findPending(ctx context.Context, id string) (*pending, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return pendingTable.Find(ctx, db, id)
}

func pendingWith(ctx context.Context, checksum string) (*pending, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return pendingTable.First(ctx, db, "WHERE checksum = ? AND status = ? LIMIT 1", checksum, inboxOpen)
}

func (p *pending) suggest(ctx context.Context) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	detected, err := database.OptionalJSON(p.Detected)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE document_inbox SET reason = ?, detail = ?, document_type_id = ?, record_type = ?, record_id = ?, found_identifier = ?, detected = ? WHERE id = ? AND status = ?",
		p.Reason, p.Problem, p.KindID, p.RecordType, p.RecordID, p.Identifier, detected, p.ID, inboxOpen)
	return err
}

func (p *pending) close(ctx context.Context, status string, documentID, by *string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE document_inbox SET status = ?, resolved_document_id = ?, resolved_by = ?, resolved_at = CURRENT_TIMESTAMP(6) WHERE id = ? AND status = ?",
		status, documentID, by, p.ID, inboxOpen)
	return err
}

func everyOwnerRule(ctx context.Context) ([]ownerRule, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return ruleTable.Select(ctx, db, "ORDER BY position")
}

func replaceOwnerRules(ctx context.Context, tx *database.Tx, rules []reading.OwnerRule) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM document_owner_rules"); err != nil {
		return err
	}
	for position, rule := range rules {
		if err := ruleTable.Insert(ctx, tx, &ownerRule{clock.NewID(), rule.Pattern, rule.RecordType, rule.Field, position}); err != nil {
			return err
		}
	}
	return nil
}

type deliverySearch struct {
	record, user string
	customers    bool
	from, until  *time.Time
}

func (s *deliverySearch) statement() *database.Statement {
	where := database.NewStatement("WHERE 1 = 1")
	if s.record != "" {
		where.Add(" AND record_id = ?", s.record)
	}
	if s.user != "" {
		where.Add(" AND user_id = ?", s.user)
	}
	if s.customers {
		where.Add(" AND customer_name IS NOT NULL")
	}
	if s.from != nil {
		where.Add(" AND downloaded_at >= ?", *s.from)
	}
	if s.until != nil {
		where.Add(" AND downloaded_at < ?", *s.until)
	}
	return where
}

func deliveries(ctx context.Context, search *deliverySearch, offset, limit int) (found []delivery, total int, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	found, err = deliveryTable.Where(ctx, db, search.statement().Add(" ORDER BY downloaded_at DESC, id DESC LIMIT ? OFFSET ?", limit, offset))
	if err != nil {
		return nil, 0, err
	}
	count, err := database.SelectFirst(ctx, db, database.Value[int], database.NewStatement("SELECT COUNT(*) FROM library_downloads ").Append(search.statement()))
	if count != nil {
		total = *count
	}
	return found, total, err
}
