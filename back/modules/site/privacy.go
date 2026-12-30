package site

import (
	"context"

	"aphel/access"
	"aphel/contracts/privacy"
	"aphel/contracts/site"
)

const privacySource = "site.customers"

func subjectCustomers(ctx context.Context, request *privacy.SubjectRequest) []privacy.SubjectOutcome {
	var ids []string
	for _, known := range request.Records {
		if known.Type == site.CustomerType {
			ids = append(ids, known.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	data, err := answerSubject(ctx, request, ids)
	return []privacy.SubjectOutcome{{Source: privacySource, Data: data, Err: err}}
}

func answerSubject(ctx context.Context, request *privacy.SubjectRequest, ids []string) (any, error) {
	if request.Action == privacy.Export {
		items, err := exportCustomers(ctx, ids)
		if err != nil {
			return nil, err
		}
		return object{"affected": len(items), "items": items}, nil
	}
	ctx = access.With(ctx, access.System().ActingAs("privacy", request.ID))
	affected := 0
	for _, id := range ids {
		closed, err := closeCustomer(ctx, id)
		if err != nil {
			return nil, err
		}
		if closed {
			affected++
		}
	}
	return object{"affected": affected}, nil
}
