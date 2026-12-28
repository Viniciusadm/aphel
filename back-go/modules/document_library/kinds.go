package document_library

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/document_library/reading"
	"aphel/tenant"
)

const (
	codeKindMissing      = "document_type_not_found"
	codeKeyTaken         = "document_type_key_taken"
	codeKindInvalid      = "document_type_invalid"
	codeKindInUse        = "document_type_in_use"
	codeDocumentMissing  = "document_not_found"
	codeDocumentInvalid  = "document_invalid"
	codeOwnerNotAllowed  = "document_owner_not_allowed"
	codePendingMissing   = "document_inbox_item_not_found"
	codePendingClosed    = "document_inbox_item_closed"
	codeOwnerRuleInvalid = "document_owner_rules_invalid"
	codeFileMissing      = "document_file_missing"
)

func refused(code, message string, violations ...fault.Violation) error {
	failure := fault.Fields(message, violations...)
	failure.Code = code
	return failure
}

func refusedField(code, message, field, problem string) error {
	return refused(code, message, fault.Violation{Field: field, Message: problem})
}

func kindMissing() error {
	return fault.New(fault.NotFound, codeKindMissing, "document type not found")
}

func identified(written string, missing func() error) (string, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return "", missing()
	}
	return id, nil
}

func knownKinds(ctx context.Context) (func(string) bool, error) {
	registry, err := module.Registry(ctx)
	return func(kind string) bool { return registry.Find(kind) != nil }, err
}

func checked(ctx context.Context, written *reading.Written) error {
	known, err := knownKinds(ctx)
	if err != nil {
		return err
	}
	if problems := written.Check(known); len(problems) > 0 {
		return refused(codeKindInvalid, "check the highlighted fields", problems...)
	}
	return nil
}

func listKinds(ctx context.Context) ([]reading.Kind, error) {
	if err := access.Require(ctx, canRead); err != nil {
		return nil, err
	}
	kinds, err := everyKind(ctx)
	return append([]reading.Kind{}, kinds...), err
}

func createKind(ctx context.Context, written reading.Written) (*reading.Kind, error) {
	return saveKind(ctx, "", written)
}

func updateKind(ctx context.Context, path string, written reading.Written) (*reading.Kind, error) {
	id, err := identified(path, kindMissing)
	if err != nil {
		return nil, err
	}
	return saveKind(ctx, id, written)
}

func saveKind(ctx context.Context, id string, written reading.Written) (*reading.Kind, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	if err := checked(ctx, &written); err != nil {
		return nil, err
	}
	event, changed := "document_type.created", change.Field{Field: "name"}
	save := kindTable.Insert
	if id != "" {
		previous, err := findKind(ctx, id)
		if err != nil {
			return nil, err
		}
		if previous == nil {
			return nil, kindMissing()
		}
		event, changed.Old, save = "document_type.updated", previous.Name, kindTable.Update
	}
	kind := written.Kind(id)
	taken, err := keyTaken(ctx, kind.Key, id)
	if err != nil {
		return nil, err
	}
	if taken {
		return nil, fault.New(fault.Conflict, codeKeyTaken, "another document type already uses this key")
	}
	if id == "" {
		kind.ID = clock.NewID()
	}
	changed.New = kind.Name
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return kind, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := save(ctx, tx, kind); err != nil {
			return err
		}
		return announceKind(ctx, tx, kind, event, changed)
	})
}

func announceKind(ctx context.Context, tx *database.Tx, kind *reading.Kind, event string, changes ...change.Field) error {
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: typeKind, ID: kind.ID}, Type: event, Payload: map[string]any{"key": kind.Key}, Changes: changes,
	})
}

func deleteKind(ctx context.Context, path string) error {
	id, err := identified(path, kindMissing)
	if err != nil {
		return err
	}
	if err := access.Require(ctx, canManage); err != nil {
		return err
	}
	kind, err := findKind(ctx, id)
	if err != nil {
		return err
	}
	if kind == nil {
		return kindMissing()
	}
	used, err := kindInUse(ctx, id)
	if err != nil {
		return err
	}
	if used {
		return fault.New(fault.Conflict, codeKindInUse, "documents of this type exist; deactivate the type instead of deleting it")
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := kindTable.Delete(ctx, tx, kind); err != nil {
			return err
		}
		return announceKind(ctx, tx, kind, "document_type.deleted")
	})
}

func storedOwnerRules(ctx context.Context) ([]reading.OwnerRule, error) {
	stored, err := everyOwnerRule(ctx)
	rules := make([]reading.OwnerRule, len(stored))
	for index, rule := range stored {
		rules[index] = reading.OwnerRule{Pattern: rule.Pattern, RecordType: rule.RecordType, Field: rule.Field}
	}
	return rules, err
}

func listOwnerRules(ctx context.Context) ([]reading.OwnerRule, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	return storedOwnerRules(ctx)
}

func saveOwnerRules(ctx context.Context, body ownerRulesBody) ([]reading.OwnerRule, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	known, err := knownKinds(ctx)
	if err != nil {
		return nil, err
	}
	if problems := reading.CheckOwnerRules(body.Rules, known); len(problems) > 0 {
		return nil, refused(codeOwnerRuleInvalid, "check the highlighted fields", problems...)
	}
	rules := reading.TidyOwnerRules(body.Rules)
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return rules, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return replaceOwnerRules(ctx, tx, rules) })
}
