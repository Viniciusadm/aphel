package trash

import (
	"aphel/database"
	"aphel/record"
)

type Exclusion interface {
	Hide(s *database.Statement, entity *record.Entity, alias string)
}
