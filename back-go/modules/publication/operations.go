package publication

import (
	"context"

	"aphel/contracts/publication"
	"aphel/module"
)

const (
	usualPage = 20
	largePage = 100
)

func writes(description string) module.Spec {
	return module.Spec{Description: description, Effect: module.Writes, Durable: true}
}

func reads(description string) module.Spec {
	return module.Spec{Description: description, Effect: module.Reads}
}

var operations = []any{
	module.Handle(publication.CaptureDraft, writes("Capture the saved draft of a publishable record as a revision: { record_type, record_id, expected_version, note? } -> revision"),
		func(ctx context.Context, input publication.CaptureInput) (*publication.Revision, error) {
			captured, err := capture(ctx, input)
			return captured.shown(false), err
		}),
	module.Handle(publication.RequestPublish, writes("Publish a revision now or at a time (UTC), subject to approval policies: { revision_id, at?, idempotency_key } -> request"),
		func(ctx context.Context, input publication.RequestInput) (*publication.Request, error) {
			return answered(requestPublication(ctx, input))
		}),
	module.Handle(publication.WithdrawActive, writes("Withdraw the published revision of a record: { record_type, record_id, idempotency_key } -> request"),
		func(ctx context.Context, input publication.WithdrawInput) (*publication.Request, error) {
			return answered(withdraw(ctx, input))
		}),
	module.Handle(publication.CancelRequest, writes("Cancel an open publication request: { id } -> request"),
		func(ctx context.Context, input publication.IDInput) (*publication.Request, error) {
			return answered(cancel(ctx, input.ID))
		}),
	module.Handle(publication.RetryRequest, writes("Retry a failed publication request: { id } -> request"),
		func(ctx context.Context, input publication.IDInput) (*publication.Request, error) {
			return answered(retry(ctx, input.ID))
		}),
	module.Handle(publication.RestoreDraft, writes("Copy a revision back into the draft fields: { revision_id, expected_version } -> record"), restore),
	module.Handle(publication.ReadStatus, reads("Publication status of a record: { record_type, record_id } -> status"),
		func(ctx context.Context, input publication.RecordInput) (*publication.Status, error) {
			return status(ctx, input.RecordType, input.RecordID)
		}),
	module.Handle(publication.ListOfRevisions, reads("Revisions of a record without payloads: { record_type, record_id, page?, per_page? } -> { data, total }"), listForOperation),
	module.Handle(publication.RevisionContents, reads("One revision with its payload: { id } -> revision"),
		func(ctx context.Context, input publication.IDInput) (*publication.Revision, error) {
			return whole(readRevision(ctx, input.ID))
		}),
}

func listForOperation(ctx context.Context, input publication.RecordInput) (*publication.RevisionPage, error) {
	size, number := usualPage, 1
	if input.PerPage != nil {
		size = min(max(int(*input.PerPage), 1), largePage)
	}
	if input.Page != nil {
		number = max(int(*input.Page), 1)
	}
	return pageOfRevisions(ctx, input.RecordType, input.RecordID, size, (number-1)*size)
}
