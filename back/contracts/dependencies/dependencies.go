package dependencies

import (
	"context"

	"aphel/change"
	"aphel/database"
	"aphel/module"
)

const (
	Key      = "dependencies"
	Added    = "dependency.added"
	Removed  = "dependency.removed"
	Resolved = "dependency.resolved"
	CodeOpen = "dependencies_open"
)

var Contract = module.Contract{Name: "dependencies", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: "dependencies.writer", Kind: module.ExtensionPointKey, Description: "Adds and lists \"record A depends on record B\" links between staged records of any type, inside the caller's transaction"},
	{Key: Added, Kind: module.EventKey, Description: "A record started depending on another record"},
	{Key: Removed, Kind: module.EventKey, Description: "A dependency between two records was removed"},
	{Key: Resolved, Kind: module.EventKey, Description: "A record this one depends on reached a done or canceled stage; payload carries how many dependencies are still open"},
}}

type Writer interface {
	Add(ctx context.Context, tx *database.Tx, record, dependsOn change.Ref) error
	DependsOn(ctx context.Context, record change.Ref) ([]change.Ref, error)
	Dependents(ctx context.Context, record change.Ref) ([]change.Ref, error)
}
