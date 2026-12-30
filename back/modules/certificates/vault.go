package certificates

import (
	"context"
	"fmt"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/party"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/record"
	"aphel/records"
	"aphel/secrets"
	"aphel/tenant"
	"aphel/text"
)

const (
	codeNotFound        = "certificate_not_found"
	codeRecordNotFound  = "certificate_record_not_found"
	codeMismatch        = "certificate_holder_mismatch"
	codeNoIdentity      = "certificate_identity_unavailable"
	codeWithoutDocument = "certificate_record_without_document"
	codeExpired         = "certificate_expired"

	eventAdded    = "certificate.added"
	eventReplaced = "certificate.replaced"
	eventRemoved  = "certificate.removed"
	eventExpiring = "certificate.expiring"
	eventExpired  = "certificate.expired"
	eventUsed     = "certificate.used"

	longestKind    = 16
	longestName    = 255
	longestSerial  = 100
	longestPurpose = 200
)

func secretOf(id string) secrets.Key {
	return secrets.Key{OwnerType: "certificate", OwnerID: id, Name: "private_key"}
}

func notFound() error {
	return fault.New(fault.NotFound, codeNotFound, "este registro não tem certificado digital")
}

func mayView(ctx context.Context) error {
	scope, err := access.From(ctx)
	if err != nil || scope.Has(canView) {
		return err
	}
	return scope.Require(canManage)
}

func loadRecord(ctx context.Context, of change.Ref) (*record.Entity, record.Values, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, nil, err
	}
	if entity := registry.Find(of.Type); entity != nil {
		if values, err := records.Load(ctx, entity, of.ID); err == nil && values != nil {
			return entity, values, nil
		}
	}
	return nil, nil, fault.New(fault.NotFound, codeRecordNotFound, "registro não encontrado")
}

func documentIn(entity *record.Entity, values record.Values, scheme string) *string {
	points, declared := party.PointsOf(entity)
	if !declared {
		return nil
	}
	for _, field := range points.IdentifierFields(scheme) {
		written, _ := values[field].(string)
		if document := text.Digits(written); document != "" {
			return &document
		}
	}
	return nil
}

func (c *certificate) summary() map[string]any {
	return map[string]any{
		"certificate_id": c.ID, "record_type": c.RecordType, "record_id": c.RecordID, "kind": c.Kind, "holder_name": c.Holder,
		"holder_document": c.Document, "issuer": c.Issuer, "not_after": clock.Offset(c.NotAfter), "fingerprint": c.Fingerprint,
	}
}

func (c *certificate) announce(ctx context.Context, tx *database.Tx, event string, added map[string]any) error {
	content, of := c.summary(), c.record()
	for key, value := range added {
		content[key] = value
	}
	return change.Record(ctx, tx, change.Mutation{Record: &of, Type: event, Payload: content})
}

func checkHolder(entity *record.Entity, values record.Values, found *opened, known []profile) error {
	if found.holder.identifier == nil {
		return fault.Newf(fault.Validation, codeMismatch, "o certificado de %s não traz um documento que identifique o titular", found.holder.name)
	}
	expected := documentIn(entity, values, *found.holder.identifier)
	if expected == nil {
		named := ""
		for _, profile := range known {
			if profile.Kind == found.holder.kind {
				named = profile.Document
				break
			}
		}
		return fault.New(fault.Validation, codeWithoutDocument, fmt.Sprintf("cadastre o %s do registro antes de enviar o certificado %s", named, found.holder.kind))
	}
	if *expected != *found.holder.document {
		return fault.Newf(fault.Validation, codeMismatch, "o certificado é de %s (%s), que não é o documento deste registro", found.holder.name, *found.holder.document)
	}
	return nil
}

func (o *opened) onto(row *certificate) {
	row.Kind, row.Holder, row.Document = text.Cut(o.holder.kind, longestKind), text.Cut(o.holder.name, longestName), o.holder.document
	row.Responsible, row.ResponsibleDocument, row.ResponsibleBirth = nil, o.holder.responsibleDocument, o.holder.responsibleBirth
	if o.holder.responsible != nil {
		name := text.Cut(*o.holder.responsible, longestName)
		row.Responsible = &name
	}
	row.Issuer, row.Serial = text.Cut(nameOf(o.leaf.Issuer), longestName), text.Cut(serialOf(o.leaf), longestSerial)
	row.Fingerprint, row.NotBefore, row.NotAfter, row.Chain, row.NotifiedDays = fingerprintOf(o.leaf), o.leaf.NotBefore.UTC(), o.leaf.NotAfter.UTC(), o.chain, nil
}

func keep(ctx context.Context, of change.Ref, file []byte, password string) (*certificate, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	entity, values, err := loadRecord(ctx, of)
	if err != nil {
		return nil, err
	}
	known, err := profiles(ctx)
	if err != nil {
		return nil, err
	}
	if len(known) == 0 {
		return nil, fault.New(fault.Validation, codeNoIdentity, "nenhum plugin instalado sabe ler o titular deste tipo de certificado")
	}
	found, err := open(file, password, known)
	if err != nil {
		return nil, err
	}
	if err := checkHolder(entity, values, found, known); err != nil {
		return nil, err
	}
	now := clock.Now()
	if !found.leaf.NotAfter.After(now) {
		return nil, fault.New(fault.Validation, codeExpired, "este certificado já venceu")
	}
	current, err := findOf(ctx, of)
	if err != nil {
		return nil, err
	}
	return store(ctx, of, current, found, now)
}

func store(ctx context.Context, of change.Ref, current *certificate, found *opened, now time.Time) (*certificate, error) {
	row := &certificate{ID: clock.NewID(), RecordType: of.Type, RecordID: of.ID, CreatedBy: records.Creator(ctx)}
	event, added := eventAdded, map[string]any{}
	if current != nil {
		*row = *current
		event, added["previous_fingerprint"] = eventReplaced, current.Fingerprint
	}
	found.onto(row)
	stored.Touch(row, now, current == nil)
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return row, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		write := stored.Insert
		if current != nil {
			write = stored.Update
		}
		if err := write(ctx, tx, row); err != nil {
			return err
		}
		if err := secrets.Store(ctx, tx, secretOf(row.ID), found.key); err != nil {
			return err
		}
		return row.announce(ctx, tx, event, added)
	})
}

func remove(ctx context.Context, of change.Ref) error {
	if err := access.Require(ctx, canManage); err != nil {
		return err
	}
	if _, _, err := loadRecord(ctx, of); err != nil {
		return err
	}
	row, err := findOf(ctx, of)
	if err != nil {
		return err
	}
	if row == nil {
		return notFound()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := stored.Delete(ctx, tx, row); err != nil {
			return err
		}
		if err := secrets.Remove(ctx, tx, secretOf(row.ID)); err != nil {
			return err
		}
		return row.announce(ctx, tx, eventRemoved, nil)
	})
}

func forget(ctx context.Context, tx *database.Tx, _ *record.Entity, of change.Ref) error {
	id, err := dropOf(ctx, tx, of)
	if err != nil || id == nil {
		return err
	}
	return secrets.Remove(ctx, tx, secretOf(*id))
}
