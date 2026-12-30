package esign

import (
	"context"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

const (
	requestsTable = "esign_requests"
	signersTable  = "esign_signers"
	receiptsTable = "esign_notice_receipts"

	statusQueued        = "queued"
	statusSending       = "sending"
	statusSent          = "sent"
	statusCancelPending = "cancel_pending"
	statusCancelling    = "cancelling"
	statusUnknown       = "delivery_unknown"
	statusFailed        = "failed"
	statusCompleted     = "completed"
	statusRefused       = "refused"
	statusCancelled     = "cancelled"
	statusExpired       = "expired"

	signerPending = "pending"
	signerSigned  = "signed"
	signerRefused = "refused"

	mostListed = 100
	mostOwners = 20
)

type signer struct {
	ID         string        `db:"id,key" json:"id"`
	RequestID  string        `db:"request_id" json:"-"`
	Position   int           `db:"position" json:"-"`
	Name       string        `db:"name" json:"name"`
	Email      string        `db:"email" json:"email"`
	ContactID  *string       `db:"contact_id" json:"contact_id"`
	ProviderID *string       `db:"provider_signer_id" json:"-"`
	Status     string        `db:"status" json:"status"`
	SignedAt   *clock.Moment `db:"signed_at" json:"signed_at"`
	RefusedAt  *clock.Moment `db:"refused_at" json:"refused_at"`
}

type request struct {
	ID           string        `db:"id,key" json:"id"`
	RecordType   string        `db:"record_type" json:"record_type"`
	RecordID     string        `db:"record_id" json:"record_id"`
	RelatedType  *string       `db:"related_type" json:"related_type"`
	RelatedID    *string       `db:"related_id" json:"related_id"`
	FileID       string        `db:"file_id" json:"file_id"`
	FileName     string        `db:"file_name" json:"file_name"`
	Provider     string        `db:"provider" json:"provider"`
	Ordered      bool          `db:"ordered" json:"ordered"`
	EnvelopeID   string        `db:"provider_envelope_id" json:"-"`
	DocumentID   *string       `db:"provider_document_id" json:"-"`
	Status       string        `db:"status" json:"status"`
	Message      *string       `db:"message" json:"message"`
	SignedFileID *string       `db:"signed_file_id" json:"signed_file_id"`
	CreatedBy    string        `db:"created_by" json:"created_by"`
	CreatedAt    clock.Moment  `db:"created_at" json:"created_at"`
	UpdatedAt    clock.Moment  `db:"updated_at" json:"updated_at"`
	CompletedAt  *clock.Moment `db:"completed_at" json:"completed_at"`
	Signers      []signer      `json:"signers"`
}

func (r *request) record() change.Ref { return change.Ref{Type: r.RecordType, ID: r.RecordID} }

func (r *request) open() bool {
	switch r.Status {
	case statusSent, statusCancelPending, statusCancelling, statusUnknown:
		return true
	}
	return false
}

var (
	requestTable = table.New[request](requestsTable)
	signerTable  = table.New[signer](signersTable)
)

func (r *request) insert(ctx context.Context, tx *database.Tx) error {
	if err := requestTable.Insert(ctx, tx, r); err != nil {
		return err
	}
	for index := range r.Signers {
		if err := signerTable.Insert(ctx, tx, &r.Signers[index]); err != nil {
			return err
		}
	}
	return nil
}

func findRequest(ctx context.Context, id string) (*request, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return requestTable.Find(ctx, db, id)
}

func withSigners(ctx context.Context, requests ...request) ([]request, error) {
	if len(requests) == 0 {
		return []request{}, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	ids, places := make([]string, len(requests)), map[string]*request{}
	for index := range requests {
		requests[index].Signers = []signer{}
		ids[index], places[requests[index].ID] = requests[index].ID, &requests[index]
	}
	signers, err := signerTable.Where(ctx, db, database.NewStatement("WHERE request_id IN ").AddList(ids).Add(" ORDER BY position"))
	for _, one := range signers {
		places[one.RequestID].Signers = append(places[one.RequestID].Signers, one)
	}
	return requests, err
}

func lockRequest(ctx context.Context, tx *database.Tx, id string) (*request, error) {
	return requestTable.First(ctx, tx, "WHERE id = ? FOR UPDATE", id)
}

func (r *request) lockSigners(ctx context.Context, tx *database.Tx) (err error) {
	r.Signers, err = signerTable.Select(ctx, tx, "WHERE request_id = ? ORDER BY position FOR UPDATE", r.ID)
	return err
}

func findByReference(ctx context.Context, provider string, references []string) (*request, error) {
	if len(references) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := requestTable.Where(ctx, db, database.NewStatement("WHERE provider = ? AND (provider_envelope_id IN ", provider).AddList(references).
		Add(" OR provider_document_id IN ").AddList(references).Add(") ORDER BY created_at DESC LIMIT 1"))
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

func requestsOf(ctx context.Context, record change.Ref) ([]request, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return requestTable.Select(ctx, db, "WHERE record_type = ? AND record_id = ? ORDER BY created_at DESC LIMIT ?", record.Type, record.ID, mostListed)
}

func requestsIn(ctx context.Context, statuses []string, search string, offset, limit int) (found []request, total int, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	where := database.NewStatement("WHERE status IN ").AddList(statuses)
	if search != "" {
		where.Add(" AND (").AddLike("file_name", search).Add(" OR EXISTS (SELECT 1 FROM esign_signers s WHERE s.request_id = esign_requests.id AND (")
		where.AddLike("s.name", search).Add(" OR ").AddLike("s.email", search).Add(")))")
	}
	count, err := database.SelectFirst(ctx, db, database.Value[int], database.NewStatement("SELECT COUNT(*) FROM esign_requests ").Append(where))
	if err != nil || count == nil || *count <= offset {
		if count != nil {
			total = *count
		}
		return nil, total, err
	}
	found, err = requestTable.Where(ctx, db, where.Add(" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", limit, offset))
	return found, *count, err
}

func (r *request) move(ctx context.Context, tx *database.Tx, status string) error {
	now := clock.Now()
	var completed *time.Time
	if status == statusCompleted {
		completed = &now
	}
	_, err := database.Exec(ctx, tx, "UPDATE esign_requests SET status = ?, updated_at = ?, completed_at = COALESCE(?, completed_at) WHERE id = ?", status, now, completed, r.ID)
	r.Status = status
	return err
}

func (s *signer) move(ctx context.Context, tx *database.Tx, status string) error {
	column := "refused_at"
	if status == signerSigned {
		column = "signed_at"
	}
	_, err := database.Exec(ctx, tx, "UPDATE esign_signers SET status = ?, "+column+" = ? WHERE id = ?", status, clock.Now(), s.ID)
	s.Status = status
	return err
}

func (r *request) allSigned(ctx context.Context, tx *database.Tx) error {
	_, err := database.Exec(ctx, tx, "UPDATE esign_signers SET status = ?, signed_at = ? WHERE request_id = ?", signerSigned, clock.Now(), r.ID)
	for index := range r.Signers {
		r.Signers[index].Status = signerSigned
	}
	return err
}

func (r *request) identify(ctx context.Context, tx *database.Tx, envelope, document string, signers []string) error {
	r.EnvelopeID, r.DocumentID = envelope, &document
	if _, err := database.Exec(ctx, tx, "UPDATE esign_requests SET provider_envelope_id = ?, provider_document_id = ? WHERE id = ?", envelope, document, r.ID); err != nil {
		return err
	}
	for index := range r.Signers[:min(len(r.Signers), len(signers))] {
		r.Signers[index].ProviderID = &signers[index]
		if _, err := database.Exec(ctx, tx, "UPDATE esign_signers SET provider_signer_id = ? WHERE id = ?", signers[index], r.Signers[index].ID); err != nil {
			return err
		}
	}
	return nil
}

func (r *request) keepSigned(ctx context.Context, tx *database.Tx, file string) error {
	_, err := database.Exec(ctx, tx, "UPDATE esign_requests SET signed_file_id = ?, updated_at = ? WHERE id = ?", file, clock.Now(), r.ID)
	return err
}

func receive(ctx context.Context, tx *database.Tx, receipt string, requestID *string, event string) (fresh bool, err error) {
	added, err := database.Exec(ctx, tx, "INSERT IGNORE INTO esign_notice_receipts (id, receipt_key, request_id, event_name) VALUES (?, ?, ?, ?)", clock.NewID(), receipt, requestID, event)
	return added == 1, err
}

func recentSenders(ctx context.Context) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string], "SELECT created_by FROM esign_requests GROUP BY created_by ORDER BY MAX(created_at) DESC LIMIT ?", mostOwners)
}

type used struct {
	provider string
	requests int
}

func usage(ctx context.Context) (providers []string, total int, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	found, err := database.All(ctx, db, func(row database.Row) (one used, err error) {
		return one, row.Scan(&one.provider, &one.requests)
	}, "SELECT provider, COUNT(*) FROM esign_requests GROUP BY provider ORDER BY provider")
	providers = []string{}
	for _, one := range found {
		providers, total = append(providers, one.provider), total+one.requests
	}
	return providers, total, err
}

func purge(ctx context.Context, tx *database.Tx) error {
	for _, name := range []string{receiptsTable, signersTable, requestsTable} {
		if _, err := database.Exec(ctx, tx, "DELETE FROM "+name); err != nil {
			return err
		}
	}
	return nil
}
