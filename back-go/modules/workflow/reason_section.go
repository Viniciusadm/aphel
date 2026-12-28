package workflow

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"aphel/clock"
	"aphel/contracts/configuration"
	contract "aphel/contracts/workflow"
	"aphel/database"
	"aphel/payload"
	"aphel/portable"
)

const (
	reasonsKey = "lost_reasons"
	reasonItem = "lost_reason"
)

type packageReason struct {
	_    payload.Strict
	Key  string `json:"key"`
	Name string `json:"name"`
}

var reasonsSection = &portable.Section[[]packageReason]{
	Name: reasonsKey, Place: 40, Read: exportReasons, Check: validateReasons, Steps: reasonSteps,
}

func exportReasons(ctx context.Context) (any, error) {
	known, keyed, err := keyedReasons(ctx)
	exported := []packageReason{}
	for index := range known {
		if known[index].Active {
			exported = append(exported, packageReason{Key: keyed[index].Key, Name: known[index].Name})
		}
	}
	return exported, err
}

func validateReasons(_ context.Context, _ *configuration.Package, content []packageReason, issues *portable.Issues) error {
	if len(content) > mostReasons {
		issues.Add("", "too_many_lost_reasons", fmt.Sprintf("a package can have at most %d lost reasons", mostReasons))
	}
	keys := map[string]bool{}
	for index, reason := range content {
		path := strconv.Itoa(index)
		issues.Key(reason.Key, path+".key", keys)
		if _, ok := tidyName(reason.Name); !ok {
			issues.Add(path+".name", "invalid_name", nameProblem)
		}
	}
	return nil
}

func reasonSteps(ctx context.Context, _ *configuration.Package, content []packageReason, at time.Time) ([]portable.Step, error) {
	known, keyed, err := keyedReasons(ctx)
	if err != nil {
		return nil, err
	}
	places, next := map[string]*contract.Reason{}, 0
	for index := range known {
		places[keyed[index].Key] = &known[index]
		next = max(next, known[index].Position+1)
	}
	steps := make([]portable.Step, len(content))
	for index, entry := range content {
		name := packagedName(entry.Name)
		item, current := configuration.NewItem(reasonsKey, reasonItem, entry.Key, name), places[entry.Key]
		reason := &contract.Reason{ID: clock.NewID(), Name: name, Position: next, Active: true}
		write := reasons.Insert
		if current == nil {
			next++
			item = item.Created([]configuration.Change{{Property: "name", Proposed: name}})
		} else {
			copied := *current
			reason, write = &copied, reasons.Update
			reason.Name, reason.Active = name, true
			item = item.Compared(configuration.Diff(reasonSnapshot(current), reasonSnapshot(reason)))
		}
		steps[index] = portable.Step{Item: item, Reference: contract.LostReason, ID: reason.ID, Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
			reasons.Touch(reason, at, current == nil)
			return write(ctx, tx, reason)
		}}
	}
	return steps, nil
}

func reasonSnapshot(reason *contract.Reason) configuration.Snapshot {
	return configuration.Snapshot{{Name: "name", Value: reason.Name}, {Name: "active", Value: reason.Active}}
}
