package document_library

import (
	"context"
	"fmt"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/files"
	"aphel/modules/document_library/reading"
	"aphel/tenant"
	"aphel/text"
)

const (
	reasonUnrecognized = "unrecognized"
	reasonNoOwner      = "owner_not_found"
	reasonIncomplete   = "incomplete"
	reasonOlder        = "older_version"
	reasonSameDate     = "same_date"

	longestName       = 255
	longestDetail     = 1000
	longestIdentifier = 64
	brazilianDate     = "02/01/2006"

	keptStored  = "stored"
	keptAlready = "already_stored"
	keptPending = "pending"
)

type outcome struct {
	result   string
	document *document
	pending  *pending
}

type doubt struct {
	reason, problem string
	existing        *string
}

func (i *incoming) register(ctx context.Context, tx *database.Tx) error {
	if i.file == nil {
		return nil
	}
	return files.Register(ctx, tx, i.file)
}

func author(ctx context.Context) (*string, error) {
	scope, err := access.From(ctx)
	if err != nil || scope.IsSystem() {
		return nil, err
	}
	return &scope.UserID, nil
}

func cut(written *string, most int) *string {
	if written == nil {
		return nil
	}
	shortened := text.Cut(*written, most)
	return &shortened
}

func notKept() error {
	return refusedField(codeOwnerNotAllowed, "this document type is not kept for this kind of record", "document_type_id", "choose a type kept for this kind of record")
}

func ingest(ctx context.Context, received *incoming, content []byte) (*outcome, error) {
	if received.owner == nil {
		waiting, err := pendingWith(ctx, received.checksum)
		if err != nil {
			return nil, err
		}
		if waiting != nil {
			return &outcome{result: keptPending, pending: waiting}, nil
		}
	}
	found, err := analyze(ctx, received, content)
	if err != nil {
		return nil, err
	}
	switch {
	case found.kind == nil && found.text == nil:
		return pend(ctx, received, found, doubt{reason: reasonUnrecognized, problem: "no text could be read and the file name does not follow the type_identifier pattern"})
	case found.kind == nil:
		return pend(ctx, received, found, doubt{reason: reasonUnrecognized, problem: "no document type rule matched the text and the file name does not follow the type_identifier pattern"})
	case found.owner == nil && len(found.identifiers) > 0:
		return pend(ctx, received, found, doubt{reason: reasonNoOwner, problem: "no record has the identifier " + found.identifiers[0]})
	case found.owner == nil:
		return pend(ctx, received, found, doubt{reason: reasonNoOwner, problem: "no identifier of the owner was found in the document, its file name or its folder"})
	case !found.kind.Keeps(found.owner.Type) && received.owner != nil:
		return nil, notKept()
	case !found.kind.Keeps(found.owner.Type):
		return pend(ctx, received, found, doubt{reason: reasonNoOwner, problem: fmt.Sprintf("%s documents are not kept for %s", found.kind.Name, found.owner.Type)})
	}
	return place(ctx, received, found, received.owner != nil && (received.source == fromUpload || received.replaces))
}

func pend(ctx context.Context, received *incoming, found *analysis, why doubt) (*outcome, error) {
	problem := text.Cut(why.problem, longestDetail)
	item := &pending{
		ID: clock.NewID(), FileID: received.fileID, FileName: text.Cut(received.name, longestName), Checksum: received.checksum, Source: received.source,
		Detail: received.detail, Reason: why.reason, Problem: &problem, Detected: &found.detected, ExistingID: why.existing, Status: inboxOpen,
		CreatedAt: clock.ExactAt(clock.Now()),
	}
	if found.kind != nil {
		item.KindID = &found.kind.ID
	}
	if found.owner != nil {
		item.RecordType, item.RecordID = &found.owner.Type, &found.owner.ID
	}
	if len(found.identifiers) > 0 {
		item.Identifier = &found.identifiers[0]
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return &outcome{result: keptPending, pending: item}, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := received.register(ctx, tx); err != nil {
			return err
		}
		return pendingTable.Insert(ctx, tx, item)
	})
}

func missingValue(kind *reading.Kind, detected *reading.Detected) string {
	switch {
	case kind.Versioning == reading.Sequence && detected.Identifier == nil:
		return "the document number or identifier"
	case kind.Versioning == reading.Period && detected.Period == nil:
		return "the month it refers to"
	}
	return ""
}

func (d *document) sameSlot(kind *reading.Kind, detected *reading.Detected) bool {
	switch kind.Versioning {
	case reading.Sequence:
		return equal(d.Identifier, detected.Identifier)
	case reading.Period:
		return equal(d.Period, detected.Period)
	}
	return true
}

func equal[T comparable](left, right *T) bool {
	return left == nil && right == nil || left != nil && right != nil && *left == *right
}

func (i *incoming) doubts(kind *reading.Kind, slot []document, issued *clock.Day) *doubt {
	if issued == nil || len(slot) == 0 {
		return nil
	}
	var newest, same *document
	for index := range slot {
		current := &slot[index]
		if current.IssuedOn == nil {
			continue
		}
		if newest == nil || current.IssuedOn.After(newest.IssuedOn.Time) {
			newest = current
		}
		if same == nil && current.IssuedOn.Equal(issued.Time) {
			same = current
		}
	}
	switch {
	case newest != nil && issued.Before(newest.IssuedOn.Time):
		return &doubt{reasonOlder, fmt.Sprintf("%s: a newer one, issued on %s, is already kept", kind.Name, newest.IssuedOn.Format(brazilianDate)), &slot[0].ID}
	case same != nil:
		return &doubt{reasonSameDate, fmt.Sprintf("%s: a different file issued on %s is already kept", kind.Name, issued.Format(brazilianDate)), &same.ID}
	}
	return nil
}

func place(ctx context.Context, received *incoming, found *analysis, force bool) (*outcome, error) {
	kind, detected := found.kind, &found.detected
	missing := missingValue(kind, detected)
	name, complete := kind.FileName(detected)
	if !complete || missing != "" {
		if missing == "" {
			missing = "every value the file name pattern needs (dates, month, year or number)"
		}
		problem := kind.Name + ": could not find " + missing
		if received.owner != nil && received.source == fromUpload {
			return nil, refusedField(codeDocumentInvalid, "fill in the missing information", "metadata", problem)
		}
		return pend(ctx, received, found, doubt{reason: reasonIncomplete, problem: problem})
	}
	made, err := received.document(ctx, found, reading.WithExtension(name, received.name))
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	kept := &outcome{result: keptStored, document: made}
	var unsure *doubt
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		slot, err := currentDocuments(ctx, tx, found.owner.Type, found.owner.ID, kind.ID)
		if err != nil {
			return err
		}
		var replaced []document
		for index := range slot {
			if slot[index].sameSlot(kind, detected) {
				replaced = append(replaced, slot[index])
			}
		}
		for index := range replaced {
			if replaced[index].Checksum == received.checksum {
				kept.result, kept.document = keptAlready, &replaced[index]
				return received.register(ctx, tx)
			}
		}
		if !force {
			if unsure = received.doubts(kind, replaced, detected.IssuedOn); unsure != nil {
				return nil
			}
		}
		if err := received.register(ctx, tx); err != nil {
			return err
		}
		return made.store(ctx, tx, kind, replaced)
	})
	if err != nil {
		return nil, err
	}
	if unsure != nil {
		return pend(ctx, received, found, *unsure)
	}
	return kept, nil
}

func (i *incoming) document(ctx context.Context, found *analysis, name string) (*document, error) {
	day, err := today(ctx)
	if err != nil {
		return nil, err
	}
	by, err := author(ctx)
	if err != nil {
		return nil, err
	}
	detected := &found.detected
	status := statusValid
	if detected.ExpiresOn != nil && detected.ExpiresOn.Before(day.Time) {
		status = statusExpired
	}
	return &document{
		ID: clock.NewID(), Name: text.Cut(name, longestName), KindID: found.kind.ID, RecordType: found.owner.Type, RecordID: found.owner.ID,
		Period: detected.Period, Identifier: cut(detected.Identifier, longestIdentifier), IssuedOn: detected.IssuedOn, ExpiresOn: detected.ExpiresOn,
		Status: status, FileID: i.fileID, Checksum: i.checksum, Size: i.size, Source: i.source, SourceDetail: cut(i.detail, longestDetail),
		CreatedBy: by, CreatedAt: clock.ExactAt(clock.Now()),
	}, nil
}

func (d *document) store(ctx context.Context, tx *database.Tx, kind *reading.Kind, replaced []document) error {
	if err := documentTable.Insert(ctx, tx, d); err != nil {
		return err
	}
	ids := make([]string, len(replaced))
	for index := range replaced {
		ids[index] = replaced[index].ID
	}
	if err := markReplaced(ctx, tx, ids, d.ID); err != nil {
		return err
	}
	return d.announce(ctx, tx, "document.created", map[string]any{"document_type": kind.Key, "expires_on": d.ExpiresOn, "replaced": ids}, change.Field{Field: "name", New: d.Name})
}

func (d *document) announce(ctx context.Context, tx *database.Tx, event string, more map[string]any, changes ...change.Field) error {
	payload := map[string]any{"document_id": d.ID, "record_type": d.RecordType, "record_id": d.RecordID}
	for key, value := range more {
		payload[key] = value
	}
	return change.Record(ctx, tx, change.Mutation{Record: &change.Ref{Type: documentKind, ID: d.ID}, Type: event, Payload: payload, Changes: changes})
}
