package record

import (
	"slices"

	"aphel/access"
)

const (
	globalTrait     = "records.global"
	teamAccessTrait = "records.team_access"
)

type Entity struct {
	Type          string
	Table         string
	OwnerColumn   string
	TeamColumn    string
	DeletedColumn string
	Partition     *Partition
	Members       *Members
	Traits        []string
	Read          access.Permission
	Update        access.Permission
}

type Partition struct {
	Column string
	Value  string
}

type Members struct {
	Table        string
	RecordColumn string
	UserColumn   string
	RecordKey    string
}

func (e *Entity) Has(trait string) bool { return slices.Contains(e.Traits, trait) }
