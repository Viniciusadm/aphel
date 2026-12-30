package publication

import "aphel/fault"

const (
	codeDefinition          = "publication_definition_invalid"
	codeNotPublishable      = "publication_not_publishable"
	codeRecordNotFound      = "publication_record_not_found"
	codeRevisionNotFound    = "publication_revision_not_found"
	codeRequestNotFound     = "publication_request_not_found"
	codeRequestNotOpen      = "publication_request_not_open"
	codeRequestNotFailed    = "publication_request_not_failed"
	codeIdempotency         = "publication_idempotency_conflict"
	codePayloadTooLarge     = "publication_payload_too_large"
	codeUnauthorized        = "publication_requester_unauthorized"
	codeApprovalUnavailable = "publication_approvals_unavailable"
	codeApprovalRejected    = "approval_rejected"
	codeApprovalWithdrawn   = "approval_cancelled"
	codeNothingPublished    = "publication_nothing_published"
	codePermissionDenied    = "permission_denied"
)

func notPublishable(kind string) error {
	return fault.Newf(fault.Validation, codeNotPublishable, "%s does not take part in publication", kind)
}

func recordNotFound() error { return fault.New(fault.NotFound, codeRecordNotFound, "record not found") }

func revisionNotFound() error {
	return fault.New(fault.NotFound, codeRevisionNotFound, "revision not found")
}

func requestNotFound() error {
	return fault.New(fault.NotFound, codeRequestNotFound, "publication request not found")
}

func invalid(field, message string) error {
	return fault.Field("invalid publication command", field, message)
}

func reasonOf(err error) string {
	known := fault.From(err)
	if known.Code == "" && known.Kind == fault.Forbidden {
		return codePermissionDenied
	}
	return known.CodeName()
}

func transient(err error) bool {
	switch fault.From(err).Kind {
	case fault.Internal, fault.Persistence, fault.Unavailable, fault.RateLimited:
		return true
	}
	return false
}
