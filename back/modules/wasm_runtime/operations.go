package wasm_runtime

import (
	"context"

	"aphel/module"
	"aphel/payload"
	"aphel/records"
)

const (
	supported      = "Supported by contact, company, deal and custom object (custom.*) records; other types fail with 422 record_operation_not_supported"
	archiveSummary = "Archive a record (hides it from default lists; not a deletion): { record_type, id }. " + supported
	restoreSummary = "Unarchive an archived record (not a trash restore): { record_type, id }. " + supported
)

type recordRef struct {
	RecordType string       `json:"record_type"`
	ID         payload.UUID `json:"id"`
}

type archivedAnswer struct {
	Archived bool `json:"archived"`
}

type restoredAnswer struct {
	Restored bool `json:"restored"`
}

func setArchived(ctx context.Context, wanted recordRef, archived bool) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	entity, err := registry.Require(wanted.RecordType)
	if err != nil {
		return err
	}
	return records.SetArchived(ctx, entity, string(wanted.ID), archived)
}

var (
	archive = module.Handle(module.Operation[recordRef, archivedAnswer]{Key: "records.archive"},
		module.Spec{Description: archiveSummary, Effect: module.Writes, Durable: true},
		func(ctx context.Context, wanted recordRef) (archivedAnswer, error) {
			return archivedAnswer{true}, setArchived(ctx, wanted, true)
		})
	restore = module.Handle(module.Operation[recordRef, restoredAnswer]{Key: "records.restore"},
		module.Spec{Description: restoreSummary, Effect: module.Writes, Durable: true},
		func(ctx context.Context, wanted recordRef) (restoredAnswer, error) {
			return restoredAnswer{true}, setArchived(ctx, wanted, false)
		})
)
