package publication

import (
	"context"

	"aphel/change"
	"aphel/database"
	"aphel/module"
	"aphel/payload"
)

const (
	Key            = "publication"
	Point          = "publication.publishable"
	ActivateMoment = "publication.activate"

	Draft     = "draft"
	Published = "published"
	Withdrawn = "withdrawn"

	OpCapture   = "publication.capture"
	OpRequest   = "publication.request"
	OpWithdraw  = "publication.withdraw"
	OpCancel    = "publication.cancel"
	OpRestore   = "publication.restore"
	OpRetry     = "publication.retry"
	OpStatus    = "publication.status"
	OpRevisions = "publication.revisions"
	OpRevision  = "publication.revision"

	EventCaptured   = "publication.revision_captured"
	EventRequested  = "publication.requested"
	EventActivated  = "publication.activated"
	EventWithdrawn  = "publication.withdrawn"
	EventSuperseded = "publication.request_superseded"
	EventCancelled  = "publication.request_cancelled"
	EventBlocked    = "publication.request_blocked"
	EventFailed     = "publication.request_failed"
)

type Declaration struct {
	_          payload.Strict
	Entity     string `json:"entity"`
	Permission string `json:"permission"`
	Format     *int   `json:"format"`
}

type Publisher interface {
	Publish(ctx context.Context, tx *database.Tx, record change.Ref, reason string) error
}

var Contract = module.Contract{Name: "publication", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: Point, Kind: module.ExtensionPointKey, Description: "Entities whose fields declared with published_by = \"publication\" are published as immutable revisions; data: entity, permission and optional format"},
	{Key: OpCapture, Kind: module.OperationKey, Description: "Capture the saved draft of a record as an immutable revision"},
	{Key: OpRequest, Kind: module.OperationKey, Description: "Publish a revision now or at a time, subject to approval policies"},
	{Key: OpWithdraw, Kind: module.OperationKey, Description: "Withdraw the published revision of a record"},
	{Key: OpCancel, Kind: module.OperationKey, Description: "Cancel an open publication request"},
	{Key: OpRestore, Kind: module.OperationKey, Description: "Copy a revision back into the draft fields"},
	{Key: OpRetry, Kind: module.OperationKey, Description: "Retry a failed publication request"},
	{Key: OpStatus, Kind: module.OperationKey, Description: "Publication state of a record"},
	{Key: OpRevisions, Kind: module.OperationKey, Description: "Revisions of a record without payloads"},
	{Key: OpRevision, Kind: module.OperationKey, Description: "One revision with its payload"},
	{Key: EventActivated, Kind: module.EventKey, Description: "A revision became the published one"},
	{Key: EventWithdrawn, Kind: module.EventKey, Description: "The published revision of a record was withdrawn"},
}}
