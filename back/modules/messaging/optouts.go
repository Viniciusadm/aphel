package messaging

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/identity"
)

const (
	codeOptOutExists  = "communication_opt_out_exists"
	codeOptOutMissing = "communication_opt_out_not_found"
	codeOptedOut      = "communication_recipient_opted_out"

	eventOptedOut      = "communication.opted_out"
	eventOptOutRemoved = "communication.opt_out_removed"

	longestOptOutReason = 500
)

type optOutScope string

const (
	fromEverything optOutScope = "all"
	fromMarketing  optOutScope = "marketing"
)

type purpose string

const (
	transactional purpose = "transactional"
	marketing     purpose = "marketing"
)

func parsePurpose(written string) (purpose, bool) {
	chosen := purpose(written)
	return chosen, chosen == transactional || chosen == marketing
}

func (s optOutScope) blocks(wanted purpose) bool {
	return s == fromEverything || s == fromMarketing && wanted == marketing
}

type OptOut struct {
	ID        string       `json:"id"`
	Address   string       `json:"address"`
	Scope     optOutScope  `json:"scope"`
	Reason    *string      `json:"reason"`
	Source    string       `json:"source"`
	CreatedBy *string      `json:"created_by"`
	CreatedAt clock.Moment `json:"created_at"`
}

type OptOutRequest struct {
	Address string  `json:"address"`
	Scope   string  `json:"scope"`
	Reason  *string `json:"reason"`
}

func normalizeAddress(written string) (string, error) {
	address := strings.ToLower(strings.TrimSpace(written))
	if strings.Contains(address, "@") {
		if email, valid := identity.ParseEmail(address); valid {
			return email, nil
		}
	} else if phone := international(address); phone != "" {
		return phone, nil
	}
	return "", fault.Field("invalid opt-out", "address", "must be a valid email address or an international phone number")
}

func refuseOptedOut(ctx context.Context, wanted purpose, addresses ...string) error {
	normalized := make([]string, len(addresses))
	for index, address := range addresses {
		var err error
		if normalized[index], err = normalizeAddress(address); err != nil {
			return err
		}
	}
	found, err := optOutsOf(ctx, normalized)
	if err != nil {
		return err
	}
	for index, address := range normalized {
		if slices.ContainsFunc(found, func(kept *OptOut) bool { return kept.Address == address && kept.Scope.blocks(wanted) }) {
			return fault.New(fault.Forbidden, codeOptedOut, addresses[index]+" asked not to receive this kind of message")
		}
	}
	return nil
}

type recipientPolicy struct{}

func (recipientPolicy) CheckRecipient(ctx context.Context, address, wanted string) error {
	chosen, known := parsePurpose(wanted)
	if !known {
		chosen = transactional
	}
	return refuseOptedOut(ctx, chosen, address)
}

func listOptOuts(ctx context.Context, search string, page httpapi.Page) ([]*OptOut, int, error) {
	if err := access.Require(ctx, access.PrivacyManage); err != nil {
		return nil, 0, err
	}
	return storedOptOuts(ctx, strings.ToLower(strings.TrimSpace(search)), page.Offset(), page.Size)
}

func (o *OptOut) snapshot() map[string]any {
	return map[string]any{"address": o.Address, "scope": o.Scope, "reason": o.Reason}
}

func (r *OptOutRequest) read() (*OptOut, error) {
	address, err := normalizeAddress(r.Address)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	added := &OptOut{ID: clock.NewID(), Address: address, Scope: optOutScope(strings.TrimSpace(r.Scope)), Source: "manual", CreatedAt: clock.Moment{Time: clock.Now()}}
	if added.Scope != fromEverything && added.Scope != fromMarketing {
		problems.Check("scope", "must be all or marketing")
	}
	added.Reason = optional(strings.TrimSpace(textOr(r.Reason)))
	if utf8.RuneCountInString(textOr(added.Reason)) > longestOptOutReason {
		problems.Check("reason", fmt.Sprintf("must have at most %d characters", longestOptOutReason))
	}
	return added, problems.Failure("invalid opt-out")
}

func createOptOut(ctx context.Context, request OptOutRequest) (*OptOut, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(access.PrivacyManage); err != nil {
		return nil, err
	}
	added, err := request.read()
	if err != nil {
		return nil, err
	}
	added.CreatedBy = &scope.UserID
	return added, transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := insertOptOut(ctx, tx, added); err != nil {
			if database.Duplicated(err) {
				return fault.New(fault.Conflict, codeOptOutExists, "this address already has an opt-out")
			}
			return err
		}
		return change.Record(ctx, tx, change.Mutation{Type: eventOptedOut, Payload: added.snapshot(), Changes: []change.Field{{Field: "opt_out", New: added.snapshot()}}})
	})
}

func removeOptOut(ctx context.Context, written string) error {
	if err := access.Require(ctx, access.PrivacyManage); err != nil {
		return err
	}
	var found *OptOut
	id, valid := clock.ParseID(written)
	if valid {
		var err error
		if found, err = storedOptOut(ctx, id); err != nil {
			return err
		}
	}
	if found == nil {
		return fault.New(fault.NotFound, codeOptOutMissing, "the opt-out does not exist")
	}
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := deleteOptOut(ctx, tx, id); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{Type: eventOptOutRemoved, Payload: found.snapshot(), Changes: []change.Field{{Field: "opt_out", Old: found.snapshot()}}})
	})
}
