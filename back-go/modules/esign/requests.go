package esign

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"aphel/access"
	"aphel/authority"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/jobs"
	"aphel/tenant"
	"aphel/text"
)

const (
	mostSigners    = 20
	longestName    = 255
	longestEmail   = 254
	longestMessage = 1000
)

type writtenSigner struct {
	Name      string  `json:"name"`
	Email     string  `json:"email"`
	ContactID *string `json:"contact_id"`
}

type writtenRequest struct {
	RecordType  string          `json:"record_type"`
	RecordID    string          `json:"record_id"`
	FileID      string          `json:"file_id"`
	Signers     []writtenSigner `json:"signers,default"`
	Message     *string         `json:"message"`
	Provider    *string         `json:"provider"`
	Ordered     bool            `json:"ordered,default"`
	RelatedType *string         `json:"related_type"`
	RelatedID   *string         `json:"related_id"`
}

type sending struct {
	writtenRequest
	record      change.Ref
	related     *change.Ref
	selfSigning bool
}

func recordOf(kind, id, field string) (change.Ref, error) {
	found, err := files.ParseRecord(strings.TrimSpace(kind), strings.TrimSpace(id))
	if err != nil {
		return found, invalid("invalid record", fault.Violation{Field: field, Message: "must be a valid record type and id"})
	}
	return found, nil
}

func identifier(written, field string) (string, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return "", invalid("invalid identifier", fault.Violation{Field: field, Message: "must be a valid id"})
	}
	return id, nil
}

func trimmed(written *string) string {
	if written == nil {
		return ""
	}
	return strings.TrimSpace(*written)
}

func (w writtenRequest) sending(selfSigning bool) (made *sending, err error) {
	made = &sending{writtenRequest: w, selfSigning: selfSigning}
	if made.record, err = recordOf(w.RecordType, w.RecordID, "record_id"); err != nil {
		return nil, err
	}
	if made.FileID, err = identifier(w.FileID, "file_id"); err != nil {
		return nil, err
	}
	if kind, id := trimmed(w.RelatedType), trimmed(w.RelatedID); kind != "" && id != "" {
		related, err := recordOf(kind, id, "related_id")
		if err != nil {
			return nil, err
		}
		made.related = &related
	}
	made.Signers = slices.Clone(w.Signers)
	for index := range made.Signers {
		one := &made.Signers[index]
		written := trimmed(one.ContactID)
		if one.ContactID = nil; written == "" {
			continue
		}
		contact, err := identifier(written, fmt.Sprintf("signers.%d.contact_id", index))
		if err != nil {
			return nil, err
		}
		one.ContactID = &contact
	}
	return made, nil
}

func validEmail(email string) bool {
	local, domain, found := strings.Cut(email, "@")
	return found && len(email) <= longestEmail && local != "" && !strings.Contains(domain, "@") && strings.Contains(domain, ".") &&
		!strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".") && !strings.ContainsFunc(email, unicode.IsSpace)
}

func checkedMessage(written *string, problems *fault.Problems) *string {
	message := trimmed(written)
	if utf8.RuneCountInString(message) > longestMessage {
		problems.Check("message", fmt.Sprintf("use no máximo %d caracteres", longestMessage))
	}
	if message == "" {
		return nil
	}
	return &message
}

func (s *sending) check(selfSigning bool) error {
	var problems fault.Problems
	if !selfSigning && len(s.Signers) == 0 {
		problems.Check("signers", "informe pelo menos um signatário")
	}
	if len(s.Signers) > mostSigners {
		problems.Check("signers", fmt.Sprintf("use no máximo %d signatários", mostSigners))
	}
	if selfSigning {
		s.Signers = nil
	}
	seen := map[string]bool{}
	for index := range s.Signers {
		one := &s.Signers[index]
		one.Name, one.Email = strings.TrimSpace(one.Name), strings.ToLower(strings.TrimSpace(one.Email))
		if one.Name == "" || utf8.RuneCountInString(one.Name) > longestName {
			problems.Check(fmt.Sprintf("signers.%d.name", index), "informe o nome (até 255 caracteres)")
		}
		place := fmt.Sprintf("signers.%d.email", index)
		switch {
		case !validEmail(one.Email):
			problems.Check(place, "informe um e-mail válido")
		case seen[one.Email]:
			problems.Check(place, "e-mail repetido")
		}
		seen[one.Email] = true
	}
	if s.Message = checkedMessage(s.Message, &problems); len(problems) > 0 {
		return invalid(reviseTheRequest, problems...)
	}
	return nil
}

func (s *sending) plan(ctx context.Context, by *provider) error {
	planned, err := by.plan(ctx, s.record)
	s.Signers = nil
	for _, one := range planned {
		s.Signers = append(s.Signers, writtenSigner{Name: text.Cut(one.Name, longestName), Email: text.Cut(one.Email, longestEmail)})
	}
	return err
}

func (s *sending) checkRecords(ctx context.Context) error {
	if s.related != nil {
		if err := requireReadable(ctx, *s.related, relatedMissing); err != nil {
			return err
		}
	}
	for _, one := range s.Signers {
		if one.ContactID == nil {
			continue
		}
		err := requireReadable(ctx, change.Ref{Type: crm.Contact, ID: *one.ContactID}, func() error {
			return invalid("contato não encontrado", fault.Violation{Field: "signers", Message: "contato não encontrado"})
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *provider) checkFile(file *files.File) error {
	switch {
	case file.Size > mostReadBytes:
		return fault.New(fault.Validation, codeUnreadableFile, unreadableByModules)
	case !strings.EqualFold(file.Type, typePDF):
		return fault.New(fault.Validation, codeNotPDF, "só é possível enviar arquivos PDF para assinatura")
	case file.Size > p.MostBytes:
		return fault.Newf(fault.Validation, codeTooLarge, "o PDF passa do limite de %d MB de %s", p.MostBytes>>20, p.Label)
	}
	return nil
}

func send(ctx context.Context, asked *sending) (*request, error) {
	by, err := choose(ctx, asked.Provider, asked.selfSigning)
	if err != nil {
		return nil, err
	}
	if err := asked.check(by.SelfSigning); err != nil {
		return nil, err
	}
	if err := requireReadable(ctx, asked.record, recordMissing); err != nil {
		return nil, err
	}
	if by.SelfSigning {
		if err := asked.plan(ctx, by); err != nil {
			return nil, err
		}
	}
	if err := asked.checkRecords(ctx); err != nil {
		return nil, err
	}
	several := len(asked.Signers) > 1
	if asked.Ordered && !by.Ordered && several {
		return nil, fault.New(fault.Validation, codeOrder, by.Label+" não colhe assinaturas em ordem")
	}
	file, err := attachedFile(ctx, asked.record, asked.FileID)
	if err != nil {
		return nil, err
	}
	if err := by.checkFile(file); err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	made := asked.request(by, file, scope.UserID)
	made.Ordered = (asked.Ordered || by.SelfSigning) && several
	return made, made.queue(ctx)
}

func (s *sending) request(by *provider, file *files.File, author string) *request {
	now := clock.Moment{Time: clock.Now()}
	made := &request{
		ID: clock.NewID(), RecordType: s.record.Type, RecordID: s.record.ID, FileID: s.FileID, FileName: text.Cut(file.Name, longestName), Provider: by.Key,
		Status: statusQueued, Message: s.Message, CreatedBy: author, CreatedAt: now, UpdatedAt: now, Signers: []signer{},
	}
	if s.related != nil {
		made.RelatedType, made.RelatedID = &s.related.Type, &s.related.ID
	}
	for index, one := range s.Signers {
		made.Signers = append(made.Signers, signer{
			ID: clock.NewID(), RequestID: made.ID, Position: index, Name: one.Name, Email: one.Email, ContactID: one.ContactID, Status: signerPending,
		})
	}
	return made
}

func (r *request) queue(ctx context.Context) error {
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := r.insert(ctx, tx); err != nil {
			return err
		}
		err := r.announce(ctx, tx, eventQueued, nil, []change.Field{
			{Field: "request_id", New: r.ID}, {Field: "file_id", New: r.FileID}, {Field: "signers", New: len(r.Signers)},
			{Field: "provider", New: r.Provider}, {Field: "status", New: statusQueued},
		})
		if err != nil {
			return err
		}
		return r.schedule(ctx, tx, false)
	})
}

type delivery struct {
	RequestID string               `json:"request_id"`
	Cancel    bool                 `json:"cancel,omitempty"`
	Authority *authority.Authority `json:"authority"`
}

func (r *request) schedule(ctx context.Context, tx *database.Tx, cancel bool) error {
	captured, err := authority.Capture(ctx)
	if err != nil {
		return err
	}
	unique := deliverJob + ":" + r.ID
	if cancel {
		unique = key + ".cancel:" + r.ID
	}
	_, err = jobs.Enqueue(ctx, tx, jobs.Job{Kind: deliverJob, Payload: delivery{r.ID, cancel, captured}, MaxAttempts: 1, UniqueKey: unique})
	return err
}

func transact(ctx context.Context, work func(ctx context.Context, tx *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func (r *request) announce(ctx context.Context, tx *database.Tx, event string, extra map[string]any, changes []change.Field) error {
	type summary struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	}
	signers := []summary{}
	for _, one := range r.Signers {
		signers = append(signers, summary{one.Name, one.Status})
	}
	payload := map[string]any{
		"request_id": r.ID, "record_type": r.RecordType, "record_id": r.RecordID, "related_type": r.RelatedType, "related_id": r.RelatedID, "file_id": r.FileID,
		"file_name": r.FileName, "provider": r.Provider, "ordered": r.Ordered, "status": r.Status, "signers": signers,
	}
	for name, value := range extra {
		payload[name] = value
	}
	record := r.record()
	return change.Record(ctx, tx, change.Mutation{Record: &record, Type: event, Payload: payload, Changes: changes})
}

func openRequest(ctx context.Context, written string) (*request, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, requestMissing()
	}
	found, err := findRequest(ctx, id)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, requestMissing()
	}
	return found, requireReadable(ctx, found.record(), recordMissing)
}

func (r *request) lock(ctx context.Context, tx *database.Tx) (*request, error) {
	current, err := lockRequest(ctx, tx, r.ID)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return nil, requestMissing()
	}
	return current, current.lockSigners(ctx, tx)
}

func cancel(ctx context.Context, id string) (current *request, err error) {
	if err := access.Require(ctx, canSend); err != nil {
		return nil, err
	}
	found, err := openRequest(ctx, id)
	if err != nil {
		return nil, err
	}
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if current, err = found.lock(ctx, tx); err != nil {
			return err
		}
		previous, next, event := current.Status, statusCancelled, eventCancelled
		switch previous {
		case statusQueued:
		case statusSent:
			next, event = statusCancelPending, eventCancelQueued
			if err := current.schedule(ctx, tx, true); err != nil {
				return err
			}
		default:
			return fault.New(fault.Conflict, codeClosed, "this signature request cannot be cancelled")
		}
		if err := current.move(ctx, tx, next); err != nil {
			return err
		}
		return current.announce(ctx, tx, event, map[string]any{"source": "user"}, []change.Field{{Field: "status", Old: previous, New: next}})
	})
	return current, err
}
