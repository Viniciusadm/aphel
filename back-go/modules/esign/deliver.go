package esign

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/documents"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/jobs"
	"aphel/text"
)

const (
	deliverJob = "esign.deliver"
	attachJob  = "esign.attach_signed"

	longestTitle = 200
)

func deliver(ctx context.Context, job jobs.Reserved) error {
	var wanted delivery
	if err := job.Read(&wanted); err != nil {
		return err
	}
	id, valid := clock.ParseID(wanted.RequestID)
	if !valid {
		return fault.New(fault.Validation, "", "esign.deliver requires a request id")
	}
	if wanted.Authority == nil {
		return fault.New(fault.Validation, "", "esign.deliver requires the authority of who asked for it")
	}
	if wanted.Authority.Execution != nil {
		ctx = wanted.Authority.Execution.Within(ctx)
	}
	found, err := findRequest(ctx, id)
	if err != nil || found == nil {
		return err
	}
	expected := statusQueued
	if wanted.Cancel {
		expected = statusCancelPending
	}
	switch found.Status {
	case expected:
	case statusSending, statusCancelling, statusUnknown:
		return fault.New(fault.Conflict, "esign_delivery_unknown", "the previous provider call has an unknown outcome; reconcile it with the provider before retrying")
	default:
		return nil
	}
	if err = wanted.run(ctx, found); err != nil {
		slog.Warn("signature delivery failed", "request_id", id, "error", err)
		if failure := found.fail(ctx); failure != nil {
			return failure
		}
	}
	return err
}

func (d *delivery) run(ctx context.Context, found *request) error {
	allowed, err := d.Authority.Context(ctx)
	if err != nil {
		return err
	}
	if err := access.Require(allowed, canSend); err != nil {
		return err
	}
	if d.Cancel {
		return found.deliverCancel(allowed)
	}
	return found.deliver(allowed)
}

func (r *request) fail(ctx context.Context) error {
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		current, err := lockRequest(ctx, tx, r.ID)
		if err != nil || current == nil {
			return err
		}
		next := statusFailed
		switch current.Status {
		case statusSending, statusCancelling, statusUnknown:
			next = statusUnknown
		case statusQueued, statusCancelPending:
		default:
			return nil
		}
		previous := current.Status
		if err := current.lockSigners(ctx, tx); err != nil {
			return err
		}
		if err := current.move(ctx, tx, next); err != nil {
			return err
		}
		return current.announce(ctx, tx, eventFailed, map[string]any{"requested_by": current.CreatedBy}, []change.Field{{Field: "status", Old: previous, New: next}})
	})
}

func (r *request) reserve(ctx context.Context) (current *request, err error) {
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if current, err = r.lock(ctx, tx); err != nil {
			return err
		}
		if current.Status != r.Status {
			return fault.New(fault.Conflict, "esign_delivery_claimed", "the signature request is no longer pending")
		}
		return current.move(ctx, tx, statusUnknown)
	})
	return current, err
}

func (r *request) deliverCancel(ctx context.Context) error {
	if _, err := r.reserve(ctx); err != nil {
		return err
	}
	if err := requireReadable(ctx, r.record(), recordMissing); err != nil {
		return err
	}
	by, err := providerNamed(ctx, r.Provider)
	if err != nil {
		return err
	}
	if err := by.cancel(ctx, r.EnvelopeID); err != nil {
		return err
	}
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		current, err := r.lock(ctx, tx)
		if err != nil {
			return err
		}
		if current.Status != statusUnknown {
			return fault.New(fault.Conflict, codeClosed, closedAlready)
		}
		if err := current.move(ctx, tx, statusCancelled); err != nil {
			return err
		}
		return current.announce(ctx, tx, eventCancelled, map[string]any{"source": "user"}, []change.Field{
			{Field: "request_id", Old: r.ID, New: r.ID}, {Field: "status", Old: statusSent, New: statusCancelled},
		})
	})
}

func (r *request) envelope(ctx context.Context) (*envelopeRequest, error) {
	record := r.record()
	title, err := titleOf(ctx, record)
	if err != nil {
		return nil, err
	}
	file, err := attachedFile(ctx, record, r.FileID)
	if err != nil {
		return nil, err
	}
	if r.RelatedType != nil && r.RelatedID != nil {
		if err := requireReadable(ctx, change.Ref{Type: *r.RelatedType, ID: *r.RelatedID}, relatedMissing); err != nil {
			return nil, err
		}
	}
	content, err := contentOf(ctx, file)
	if err != nil {
		return nil, err
	}
	name := file.Name
	if title != "" {
		name = title + " - " + name
	}
	return &envelopeRequest{
		Reference: r.ID, RecordType: r.RecordType, RecordID: r.RecordID, Name: text.Cut(name, longestTitle), FileName: file.Name, Content: content,
		Signers: []documents.Signer{}, Ordered: r.Ordered, Message: r.Message,
	}, nil
}

func (r *request) deliver(ctx context.Context) error {
	prepared, err := r.envelope(ctx)
	if err != nil {
		return err
	}
	by, err := providerNamed(ctx, r.Provider)
	if err != nil {
		return err
	}
	reserved, err := r.reserve(ctx)
	if err != nil {
		return err
	}
	for _, one := range reserved.Signers {
		prepared.Signers = append(prepared.Signers, documents.Signer{Name: one.Name, Email: one.Email})
	}
	sent, err := by.send(ctx, prepared)
	if err != nil {
		return err
	}
	if err := reserved.sent(ctx, sent); err != nil || sent.Signed == nil {
		return err
	}
	content, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(*sent.Signed))
	if err != nil {
		return unavailable("o provedor devolveu um PDF assinado inválido")
	}
	return reserved.keepDocument(ctx, content)
}

func (r *request) sent(ctx context.Context, sent *documents.Envelope) error {
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		current, err := r.lock(ctx, tx)
		if err != nil {
			return err
		}
		*r = *current
		if err := r.identify(ctx, tx, sent.ID, sent.DocumentID, sent.SignerIDs); err != nil {
			return err
		}
		final := statusSent
		if sent.Completed {
			final = statusCompleted
		}
		if err := r.move(ctx, tx, final); err != nil {
			return err
		}
		r.Status = statusSent
		err = r.announce(ctx, tx, eventSent, map[string]any{"requested_by": r.CreatedBy}, []change.Field{{Field: "status", Old: statusQueued, New: statusSent}})
		if err != nil || !sent.Completed {
			return err
		}
		if err := r.allSigned(ctx, tx); err != nil {
			return err
		}
		r.Status = statusCompleted
		return r.announce(ctx, tx, eventCompleted, map[string]any{"source": "provider"}, []change.Field{{Field: "status", Old: statusSent, New: statusCompleted}})
	})
}

func (r *request) signedName() string {
	name := r.FileName
	for _, extension := range []string{".pdf", ".PDF"} {
		if stem, found := strings.CutSuffix(name, extension); found {
			name = stem
			break
		}
	}
	return name + " (assinado).pdf"
}

func (r *request) keepDocument(ctx context.Context, content []byte) error {
	record := r.record()
	file, err := files.Keep(ctx, files.Upload{Name: r.signedName(), Content: content, AttachTo: &record})
	if err != nil {
		return err
	}
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if _, err := files.Record(ctx, tx, file, &record); err != nil {
			return err
		}
		if err := r.keepSigned(ctx, tx, file.ID); err != nil {
			return err
		}
		return r.announce(ctx, tx, eventAttached, map[string]any{"signed_file_id": file.ID, "signed_file_name": file.Name}, []change.Field{{Field: "signed_file_id", New: file.ID}})
	})
	if err != nil {
		files.Discard(ctx, file)
	}
	return err
}

func attachSigned(ctx context.Context, job jobs.Reserved) error {
	var wanted struct {
		RequestID json.RawMessage `json:"request_id"`
	}
	var written string
	if job.Read(&wanted) != nil || json.Unmarshal(wanted.RequestID, &written) != nil {
		return nil
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil
	}
	found, err := findRequest(ctx, id)
	if err != nil || found == nil || found.Status != statusCompleted || found.SignedFileID != nil || found.DocumentID == nil {
		return err
	}
	allowed, err := found.owner(ctx)
	if err != nil || allowed == nil {
		return err
	}
	by, err := providerNamed(allowed, found.Provider)
	if err != nil {
		return err
	}
	content, err := by.signedDocument(allowed, found.EnvelopeID, *found.DocumentID)
	if err != nil {
		return err
	}
	complete, err := withSigners(ctx, *found)
	if err != nil {
		return err
	}
	return complete[0].keepDocument(allowed, content)
}
