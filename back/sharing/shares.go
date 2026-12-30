package sharing

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/tenant"
)

const (
	mostShares = 100
	onUser     = "user"
	onTeam     = "team"

	CodeNotFound     = "record_share_not_found"
	CodeNotAllowed   = "record_share_not_allowed"
	CodeExists       = "record_share_exists"
	CodeLimitReached = "record_shares_limit_reached"
)

type Grantee struct {
	Type string  `json:"type"`
	ID   string  `json:"id"`
	Name *string `json:"name"`
}

type Person struct {
	ID   string `json:"id"`
	Name string `json:"display_name"`
}

type Share struct {
	ID         string       `json:"id"`
	RecordType string       `json:"record_type"`
	RecordID   string       `json:"record_id"`
	Grantee    Grantee      `json:"grantee"`
	Access     string       `json:"access"`
	SharedBy   *Person      `json:"shared_by"`
	CreatedAt  clock.Moment `json:"created_at"`
	UpdatedAt  clock.Moment `json:"updated_at"`
}

type Shares struct {
	RecordType string  `json:"record_type"`
	RecordID   string  `json:"record_id"`
	OwnerID    *string `json:"owner_id"`
	CanManage  bool    `json:"can_manage"`
	Shares     []Share `json:"shares"`
}

const shareQuery = "SELECT s.id, s.record_type, s.record_id, s.grantee_type, s.grantee_id, " +
	"CASE s.grantee_type WHEN 'user' THEN gu.display_name ELSE gt.name END, s.access, s.shared_by, sb.display_name, s.created_at, s.updated_at " +
	"FROM record_shares s LEFT JOIN users gu ON s.grantee_type = 'user' AND gu.id = s.grantee_id " +
	"LEFT JOIN teams gt ON s.grantee_type = 'team' AND gt.id = s.grantee_id LEFT JOIN users sb ON sb.id = s.shared_by " +
	"WHERE s.record_type = ? AND s.record_id = ? ORDER BY s.created_at, s.id"

func scanShare(row database.Row) (found Share, err error) {
	var author, name *string
	err = row.Scan(&found.ID, &found.RecordType, &found.RecordID, &found.Grantee.Type, &found.Grantee.ID, &found.Grantee.Name,
		&found.Access, &author, &name, &found.CreatedAt, &found.UpdatedAt)
	if author != nil && name != nil {
		found.SharedBy = &Person{*author, *name}
	}
	return found, err
}

func sharesOf(ctx context.Context, q database.Querier, subject change.Ref, lock string) ([]Share, error) {
	return database.All(ctx, q, scanShare, shareQuery+lock, subject.Type, subject.ID)
}

type target struct {
	record  change.Ref
	owner   *string
	manages bool
}

func missingRecord() error {
	return fault.New(fault.NotFound, "record_not_found", "the record does not exist or you cannot read it")
}

func missingShare() error {
	return fault.New(fault.NotFound, CodeNotFound, "record share was not found")
}

func find(ctx context.Context, kind, written string) (*target, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	visible, err := scope.Visible(entity.Read)
	if err != nil {
		return nil, err
	}
	id, ok := clock.ParseID(written)
	if !ok {
		return nil, missingRecord()
	}
	owner := "NULL"
	if entity.OwnerColumn != "" {
		owner = "NULLIF(" + database.Column("r", entity.OwnerColumn) + ", '')"
	}
	statement := database.NewStatement("SELECT "+owner+" FROM "+database.Quote(entity.Table)+" r WHERE r.id = ? AND ", id)
	entity.Live(statement, scope, visible, "r")
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.SelectFirst(ctx, db, database.Value[*string], statement)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, missingRecord()
	}
	manages := *found != nil && **found == scope.UserID || scope.Has(access.RecordsShare)
	return &target{entity.Ref(id), *found, manages}, nil
}

func manageable(ctx context.Context, kind, id string) (*target, error) {
	found, err := find(ctx, kind, id)
	if err == nil && !found.manages {
		return nil, fault.New(fault.Forbidden, CodeNotAllowed, "only the owner of the record or someone with records.share can manage its shares")
	}
	return found, err
}

func list(ctx context.Context, kind, id string) (*Shares, error) {
	found, err := find(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	shares, err := sharesOf(ctx, db, found.record, "")
	return &Shares{found.record.Type, found.record.ID, found.owner, found.manages, append([]Share{}, shares...)}, err
}
