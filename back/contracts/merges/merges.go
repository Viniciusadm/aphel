package merges

import (
	"context"
	"time"

	"aphel/database"
	"aphel/module"
)

type Owner interface {
	RecordType() string
	Missing() error
	Fields() []string
	Prepare(ctx context.Context, primary, duplicate string, choices map[string]bool) (Prepared, error)
	Retire(ctx context.Context, tx *database.Tx, duplicate string, now time.Time) error
}

type Prepared interface {
	Before() any
	DuplicateName() string
	Apply(ctx context.Context, tx *database.Tx, now time.Time) (any, error)
	Persist(ctx context.Context, tx *database.Tx, now time.Time) error
}

type References interface {
	Move(ctx context.Context, tx *database.Tx, recordType, from, to string) (map[string]int64, error)
}

func OwnerOf(ctx context.Context, recordType string) (Owner, error) {
	owners, err := module.Extensions[Owner](ctx)
	if err != nil {
		return nil, err
	}
	var found Owner
	for _, owner := range owners {
		if owner.RecordType() != recordType {
			continue
		}
		if found != nil {
			return nil, nil
		}
		found = owner
	}
	return found, nil
}

func UseDuplicate(choices map[string]bool, key string, primaryEmpty, duplicateEmpty bool) bool {
	if chosen, made := choices[key]; made {
		return chosen
	}
	return primaryEmpty && !duplicateEmpty
}

type Duplicate struct {
	RecordID string   `json:"record_id"`
	Title    string   `json:"title"`
	Rules    []string `json:"rules"`
}

type Detector interface {
	Detect(ctx context.Context, recordType, id string) []Duplicate
	Survivor(ctx context.Context, recordType, id string) (string, error)
}

func PossibleDuplicates(ctx context.Context, recordType, id string) ([]Duplicate, error) {
	detector, enabled, err := module.Provider[Detector](ctx)
	if err != nil || !enabled {
		return []Duplicate{}, err
	}
	return append([]Duplicate{}, detector.Detect(ctx, recordType, id)...), nil
}

func SurvivorOf(ctx context.Context, recordType, id string) (string, error) {
	detector, enabled, err := module.Provider[Detector](ctx)
	if err != nil || !enabled {
		return "", err
	}
	return detector.Survivor(ctx, recordType, id)
}
