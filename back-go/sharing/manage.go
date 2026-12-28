package sharing

import (
	"context"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/identity"
	"aphel/tenant"
)

const (
	invalidShare = "invalid record share"
	shared       = "shared"
	updated      = "updated"
	unshared     = "unshared"
)

var events = map[string]string{shared: "record.shared", updated: "record.share_updated", unshared: "record.unshared"}

type CreateRequest struct {
	GranteeType string `json:"grantee_type"`
	GranteeID   string `json:"grantee_id"`
	Access      string `json:"access"`
}

type UpdateRequest struct {
	Access string `json:"access"`
}

func accessOf(written string, problems *fault.Problems) string {
	wanted := strings.TrimSpace(written)
	if wanted != "read" && wanted != "edit" {
		problems.Check("access", "must be read or edit")
	}
	return wanted
}

func (r *CreateRequest) grantee(ctx context.Context, owner *string, problems *fault.Problems) (found Grantee, err error) {
	found.Type = strings.TrimSpace(r.GranteeType)
	known := found.Type == onUser || found.Type == onTeam
	if !known {
		problems.Check("grantee_type", "must be user or team")
	}
	r.Access = accessOf(r.Access, problems)
	id, valid := clock.ParseID(r.GranteeID)
	if !valid {
		problems.Check("grantee_id", "must be a valid id")
	}
	if !known || !valid {
		return found, nil
	}
	found.ID = id
	query, problem := "SELECT display_name FROM users WHERE id = ? AND status = 'active'", "must be an active member of the organization"
	if found.Type == onTeam {
		query, problem = "SELECT name FROM teams WHERE id = ?", "must be a team of the organization"
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return found, err
	}
	found.Name, err = database.First(ctx, db, database.Value[string], query, id)
	switch {
	case err != nil:
		return found, err
	case found.Name == nil:
		problems.Check("grantee_id", problem)
	case found.Type == onUser && owner != nil && *owner == id:
		problems.Check("grantee_id", "is the owner of the record")
	}
	return found, nil
}

func create(ctx context.Context, kind, id string, request CreateRequest, agent *string) (*Share, error) {
	found, err := manageable(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	grantee, err := request.grantee(ctx, found.owner, &problems)
	if err != nil {
		return nil, err
	}
	if err := problems.Failure(invalidShare); err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	now := clock.Moment{Time: clock.Now()}
	added := &Share{ID: clock.NewID(), RecordType: found.record.Type, RecordID: found.record.ID, Grantee: grantee, Access: request.Access, CreatedAt: now, UpdatedAt: now}
	err = managing(ctx, found, func(tx *database.Tx, existing []Share) error {
		if slices.ContainsFunc(existing, func(known Share) bool { return known.Grantee.Type == grantee.Type && known.Grantee.ID == grantee.ID }) {
			return alreadyShared()
		}
		if len(existing) >= mostShares {
			return fault.Newf(fault.Validation, CodeLimitReached, "a record can be shared at most %d times", mostShares)
		}
		_, err := database.Exec(ctx, tx, "INSERT INTO record_shares (id, record_type, record_id, grantee_type, grantee_id, access, shared_by, created_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)", added.ID, added.RecordType, added.RecordID, grantee.Type, grantee.ID, added.Access, scope.UserID, now, now)
		if database.Duplicated(err) {
			return alreadyShared()
		}
		if err == nil {
			added.SharedBy, err = author(ctx, tx, scope.UserID)
		}
		if err != nil {
			return err
		}
		return announce(ctx, tx, shared, nil, added, agent)
	})
	return added, err
}

func author(ctx context.Context, q database.Querier, id string) (*Person, error) {
	name, err := database.First(ctx, q, database.Value[string], "SELECT display_name FROM users WHERE id = ?", id)
	if err != nil || name == nil {
		return nil, err
	}
	return &Person{id, *name}, nil
}

func alreadyShared() error {
	return fault.New(fault.Conflict, CodeExists, "the record is already shared with this user or team")
}

func managing(ctx context.Context, found *target, apply func(tx *database.Tx, existing []Share) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		existing, err := sharesOf(ctx, tx, found.record, " FOR UPDATE OF s")
		if err != nil {
			return err
		}
		return apply(tx, existing)
	})
}

func pick(existing []Share, id string) (*Share, error) {
	at := slices.IndexFunc(existing, func(known Share) bool { return known.ID == id })
	if at < 0 {
		return nil, missingShare()
	}
	return &existing[at], nil
}

func update(ctx context.Context, kind, id, written string, expected *time.Time, request UpdateRequest, agent *string) (next *Share, err error) {
	found, err := manageable(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	shareID, ok := clock.ParseID(written)
	if !ok {
		return nil, missingShare()
	}
	var problems fault.Problems
	wanted := accessOf(request.Access, &problems)
	if err := problems.Failure(invalidShare); err != nil {
		return nil, err
	}
	err = managing(ctx, found, func(tx *database.Tx, existing []Share) error {
		current, err := pick(existing, shareID)
		if err != nil {
			return err
		}
		if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
			return err
		}
		changed := *current
		next = &changed
		if current.Access == wanted {
			return nil
		}
		changed.Access, changed.UpdatedAt = wanted, clock.Moment{Time: clock.Now()}
		if _, err := database.Exec(ctx, tx, "UPDATE record_shares SET access = ?, updated_at = ? WHERE id = ?", wanted, changed.UpdatedAt, shareID); err != nil {
			return err
		}
		return announce(ctx, tx, updated, current, next, agent)
	})
	return next, err
}

func remove(ctx context.Context, kind, id, written string, agent *string) error {
	found, err := manageable(ctx, kind, id)
	if err != nil {
		return err
	}
	shareID, ok := clock.ParseID(written)
	if !ok {
		return missingShare()
	}
	return managing(ctx, found, func(tx *database.Tx, existing []Share) error {
		current, err := pick(existing, shareID)
		if err != nil {
			return err
		}
		if _, err := database.Exec(ctx, tx, "DELETE FROM record_shares WHERE id = ?", shareID); err != nil {
			return err
		}
		return announce(ctx, tx, unshared, current, nil, agent)
	})
}

func announce(ctx context.Context, tx *database.Tx, action string, before, after *Share, agent *string) error {
	known := after
	if known == nil {
		known = before
	}
	details := map[string]any{
		"share_id": known.ID, "record_type": known.RecordType, "record_id": known.RecordID,
		"grantee_type": known.Grantee.Type, "grantee_id": known.Grantee.ID, "grantee_name": known.Grantee.Name, "access": known.Access,
	}
	changes := differences(before, after)
	payload := map[string]any{"changes": changes}
	for key, value := range details {
		payload[key] = value
	}
	subject := change.Ref{Type: known.RecordType, ID: known.RecordID}
	if err := change.Record(ctx, tx, change.Mutation{Record: &subject, Type: events[action], Payload: payload, Changes: changes}); err != nil {
		return err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	details["change"], details["action"], details["actor_user_id"] = "record_share", action, scope.UserID
	affected := scope.UserID
	if known.Grantee.Type == onUser {
		affected = known.Grantee.ID
	}
	tx.AfterCommit(func(ctx context.Context) {
		identity.RecordSecurity(ctx, identity.SecurityEvent{
			UserID: &affected, Kind: identity.PermissionChanged, Subject: subject.Type + ":" + subject.ID,
			Client: identity.Client{IP: change.From(ctx).IP, Agent: agent}, Metadata: details,
		})
	})
	return nil
}

func differences(before, after *Share) []change.Field {
	sides := func(share *Share) (grantee, granted any) {
		if share == nil {
			return nil, nil
		}
		return share.Grantee.Type + ":" + share.Grantee.ID, share.Access
	}
	oldGrantee, oldAccess := sides(before)
	newGrantee, newAccess := sides(after)
	changes := []change.Field{{Field: "share.grantee", Old: oldGrantee, New: newGrantee}, {Field: "share.access", Old: oldAccess, New: newAccess}}
	return slices.DeleteFunc(changes, func(changed change.Field) bool { return changed.Old == changed.New })
}
