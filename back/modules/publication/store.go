package publication

import (
	"context"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/publication"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

const (
	requestsTable  = "publication_requests"
	revisionsTable = "publication_revisions"
	filesTable     = "publication_revision_files"
	subjectsTable  = "publication_subjects"

	ofRecord = "WHERE record_type = ? AND record_id = ?"
)

type subject struct {
	RecordID       string       `db:"record_id,key"`
	Active         *string      `db:"active_revision_id"`
	Generation     uint64       `db:"generation"`
	FirstPublished *clock.Exact `db:"first_published_at"`
}

type revision struct {
	ID           string      `db:"id,key"`
	RecordType   string      `db:"record_type"`
	RecordID     string      `db:"record_id"`
	Number       int         `db:"number"`
	Format       int         `db:"format"`
	Payload      content     `db:"payload"`
	PayloadHash  string      `db:"payload_hash"`
	DraftVersion clock.Exact `db:"draft_version"`
	Note         *string     `db:"note"`
	CreatedBy    *string     `db:"created_by"`
	CreatedAt    clock.Exact `db:"created_at"`

	title *string
}

type request struct {
	ID             string                    `db:"id,key"`
	RecordType     string                    `db:"record_type,fixed"`
	RecordID       string                    `db:"record_id,fixed"`
	Action         publication.Action        `db:"action,fixed"`
	RevisionID     *string                   `db:"revision_id,fixed"`
	Generation     uint64                    `db:"generation,fixed"`
	ExpectedActive *string                   `db:"expected_active_revision_id,fixed"`
	Status         publication.RequestStatus `db:"status"`
	RunAt          *clock.Exact              `db:"run_at"`
	RequestedBy    *string                   `db:"requested_by,fixed"`
	Key            string                    `db:"idempotency_key,fixed"`
	InputHash      string                    `db:"input_hash,fixed"`
	Attempts       int                       `db:"attempts"`
	Reason         *string                   `db:"reason_code"`
	CreatedAt      clock.Exact               `db:"created_at"`
	CompletedAt    *clock.Exact              `db:"completed_at"`
}

var (
	subjects  = table.New[subject](subjectsTable)
	revisions = table.New[revision](revisionsTable)
	requests  = table.New[request](requestsTable)
)

func (r *revision) record() change.Ref { return change.Ref{Type: r.RecordType, ID: r.RecordID} }

func (r *request) record() change.Ref { return change.Ref{Type: r.RecordType, ID: r.RecordID} }

func lockSubject(ctx context.Context, tx *database.Tx, of change.Ref) (*subject, error) {
	if _, err := database.Exec(ctx, tx, "INSERT IGNORE INTO publication_subjects (record_type, record_id) VALUES (?, ?)", of.Type, of.ID); err != nil {
		return nil, err
	}
	return subjects.First(ctx, tx, ofRecord+" FOR UPDATE", of.Type, of.ID)
}

func advance(ctx context.Context, tx *database.Tx, of change.Ref, known *subject, now time.Time) error {
	known.Generation++
	_, err := database.Exec(ctx, tx, "UPDATE publication_subjects SET generation = ?, updated_at = ? "+ofRecord, known.Generation, now, of.Type, of.ID)
	return err
}

func setActive(ctx context.Context, tx *database.Tx, of change.Ref, active *string, now time.Time) error {
	var first *time.Time
	if active != nil {
		first = &now
	}
	_, err := database.Exec(ctx, tx, "UPDATE publication_subjects SET active_revision_id = ?, first_published_at = COALESCE(first_published_at, ?), updated_at = ? "+ofRecord,
		active, first, now, of.Type, of.ID)
	return err
}

func nextNumber(ctx context.Context, tx *database.Tx, of change.Ref) (int, error) {
	number, err := database.First(ctx, tx, database.Value[int], "SELECT COALESCE(MAX(number), 0) + 1 FROM publication_revisions "+ofRecord, of.Type, of.ID)
	if err != nil {
		return 0, err
	}
	return *number, nil
}

func insertRevision(ctx context.Context, tx *database.Tx, added *revision, files []string) error {
	if err := revisions.Insert(ctx, tx, added); err != nil || len(files) == 0 {
		return err
	}
	statement := database.NewStatement("INSERT IGNORE INTO " + filesTable + " (revision_id, file_id) VALUES ")
	for index, file := range files {
		if index > 0 {
			statement.Add(", ")
		}
		statement.Add("(?, ?)", added.ID, file)
	}
	_, err := database.Run(ctx, tx, statement)
	return err
}

func revisionByID(ctx context.Context, id string) (*revision, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return revisions.Find(ctx, db, id)
}

func revisionPage(ctx context.Context, of change.Ref, titleField string, limit, offset int) (page []revision, total int, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	path := "$.title_unavailable"
	if titleField != "" {
		path = `$.fields."` + titleField + `"`
	}
	page, err = database.All(ctx, db, func(row database.Row) (found revision, err error) {
		return found, row.Scan(&found.ID, &found.RecordType, &found.RecordID, &found.Number, &found.Format, &found.PayloadHash, &found.DraftVersion,
			&found.Note, &found.CreatedBy, &found.CreatedAt, &found.title)
	}, "SELECT id, record_type, record_id, number, format, payload_hash, draft_version, note, created_by, created_at, "+
		"JSON_UNQUOTE(JSON_EXTRACT(payload, ?)) FROM publication_revisions "+ofRecord+" ORDER BY number DESC LIMIT ? OFFSET ?", path, of.Type, of.ID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	for index := range page {
		if title := page[index].title; title != nil && (*title == "" || *title == "null") {
			page[index].title = nil
		}
	}
	counted, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM publication_revisions "+ofRecord, of.Type, of.ID)
	if err != nil {
		return nil, 0, err
	}
	return page, *counted, nil
}

func lockRequest(ctx context.Context, tx *database.Tx, id string) (*request, error) {
	return requests.First(ctx, tx, "WHERE id = ? FOR UPDATE", id)
}

func requestByID(ctx context.Context, id string) (*request, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return requests.Find(ctx, db, id)
}

func requestByKey(ctx context.Context, tx *database.Tx, user, key string) (*request, error) {
	return requests.First(ctx, tx, "WHERE requested_by = ? AND idempotency_key = ? FOR UPDATE", user, key)
}

func openRequests(ctx context.Context, tx *database.Tx, of change.Ref) ([]request, error) {
	return requests.Select(ctx, tx, ofRecord+" AND status IN ("+database.Marks(len(publication.OpenStatuses))+") ORDER BY created_at, id FOR UPDATE",
		append([]any{of.Type, of.ID}, database.Arguments(publication.OpenStatuses)...)...)
}

func awaitingRequests(ctx context.Context, tx *database.Tx, of change.Ref, revisionID string) ([]request, error) {
	return requests.Select(ctx, tx, ofRecord+" AND revision_id = ? AND status = ? FOR UPDATE", of.Type, of.ID, revisionID, publication.AwaitingApproval)
}

type overview struct {
	subject  *subject
	active   *revision
	requests []request
}

func overviewOf(ctx context.Context, of change.Ref) (*overview, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found := &overview{}
	if found.subject, err = subjects.First(ctx, db, ofRecord, of.Type, of.ID); err != nil {
		return nil, err
	}
	if found.subject != nil && found.subject.Active != nil {
		if found.active, err = revisions.Find(ctx, db, *found.subject.Active); err != nil {
			return nil, err
		}
	}
	found.requests, err = requests.Select(ctx, db, ofRecord+" ORDER BY created_at DESC, id DESC LIMIT ?", of.Type, of.ID, latestRequests)
	return found, err
}

func publishedAmong(ctx context.Context, kind string, ids []string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, database.Value[string],
		database.NewStatement("SELECT record_id FROM publication_subjects WHERE active_revision_id IS NOT NULL AND record_type = ? AND record_id IN ", kind).AddList(ids))
}

func openAmong(ctx context.Context, kind string, ids []string) (map[string]*request, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	arguments := append(database.Arguments(publication.OpenStatuses), kind)
	found, err := requests.Select(ctx, db, "WHERE status IN ("+database.Marks(len(publication.OpenStatuses))+") AND record_type = ? AND record_id IN ("+
		database.Marks(len(ids))+") ORDER BY created_at, id", append(arguments, database.Arguments(ids)...)...)
	latest := make(map[string]*request, len(found))
	for index := range found {
		latest[found[index].RecordID] = &found[index]
	}
	return latest, err
}

type collectable struct {
	id     string
	record change.Ref
}

func oldRevisions(ctx context.Context, before time.Time) ([]collectable, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found collectable, err error) {
		return found, row.Scan(&found.id, &found.record.Type, &found.record.ID)
	}, "SELECT r.id, r.record_type, r.record_id FROM publication_revisions r WHERE r.created_at < ? "+
		"AND NOT EXISTS (SELECT 1 FROM publication_subjects s WHERE s.active_revision_id = r.id) "+
		"AND NOT EXISTS (SELECT 1 FROM publication_requests q WHERE q.revision_id = r.id AND q.status IN ('awaiting_approval', 'scheduled', 'ready', 'failed')) "+
		"AND (SELECT COUNT(*) FROM publication_revisions n WHERE n.record_type = r.record_type AND n.record_id = r.record_id AND n.number > r.number) >= ? "+
		"ORDER BY r.created_at LIMIT ?", before, retainedCount, collectBatch)
}

func deleteRevisions(ctx context.Context, ids []string) error {
	db, err := tenant.DB(ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	_, err = database.Run(ctx, db, database.NewStatement("DELETE FROM publication_revisions WHERE id IN ").AddList(ids))
	return err
}
