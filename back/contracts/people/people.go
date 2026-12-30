package people

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/organizations"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

const (
	Key    = "people"
	Record = "people.person"

	Read    access.Permission = "people.read"
	Create  access.Permission = "people.create"
	Update  access.Permission = "people.update"
	Delete  access.Permission = "people.delete"
	Export  access.Permission = "people.export"
	Archive access.Permission = "people.archive"

	CodeWriterUnavailable = "person_writer_unavailable"
)

var Contract = module.Contract{Name: Key, Version: "1.0.0", Keys: []module.ContractKey{
	{Key: Record, Kind: module.ReferenceKey, Description: "A person record"},
	{Key: "people.primary_organizations", Kind: module.ExtensionPointKey, Description: "Bounded primary organization maintenance snapshots"},
}}

var Resource = change.PublicResource{Key: Record, Schema: "ContactResponse", Nested: map[string]string{"company": organizations.Record}}

type Pair struct {
	_              payload.Strict
	PersonID       payload.UUID `json:"person_id"`
	OrganizationID payload.UUID `json:"organization_id"`
}

type Linked struct {
	Changed bool `json:"changed"`
}

var (
	LinkOrganization   = module.Operation[Pair, Linked]{Key: "people.link_organization"}
	UnlinkOrganization = module.Operation[Pair, Linked]{Key: "people.unlink_organization"}
)

type PrimaryOrganization struct {
	PersonID       string
	OrganizationID string
}

type PrimaryOrganizations interface {
	ByPeople(ctx context.Context, ids []string, withDeleted bool) ([]PrimaryOrganization, error)
	PeoplePage(ctx context.Context, organizations []string, after string) ([]PrimaryOrganization, error)
}

type Companies interface {
	Link(ctx context.Context, person, company string) (bool, error)
	Unlink(ctx context.Context, person, company string) (bool, error)
}

func CreateIn(ctx context.Context, tx *database.Tx, input *records.Input) (*record.Write, error) {
	entity, enabled, err := module.EnabledEntity(ctx, Record)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, unavailable()
	}
	return records.CreateIn(ctx, tx, entity, input)
}

func unavailable() error {
	return fault.New(fault.Unavailable, CodeWriterUnavailable, "person creation is not enabled")
}
