package organizations

import (
	"context"
	"reflect"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const (
	deepest = 10

	codeCycle   = "company_hierarchy_cycle"
	codeTooDeep = "company_hierarchy_too_deep"
)

func misplaced(code, problem string) error {
	failure := fault.Field("invalid company hierarchy", parentField, problem)
	failure.Code = code
	return failure
}

func cycle() error {
	return misplaced(codeCycle, "cannot be the company itself or one of its subsidiaries")
}

func parentMissing() error { return fault.Field(invalid, parentField, field.ReferenceNotFound) }

func checkParent(ctx context.Context, tx *database.Tx, draft *record.Draft) error {
	parent, chosen := draft.Values[parentField].(string)
	if !chosen || draft.Mode == record.Updating && reflect.DeepEqual(draft.Before.Values[parentField], draft.Values[parentField]) {
		return nil
	}
	if parent == draft.Record.ID {
		return cycle()
	}
	if err := access.Require(ctx, draft.Entity.Read); err != nil {
		return err
	}
	if visible, err := query.Visible(ctx, tx, draft.Entity, parent); err != nil {
		return err
	} else if !visible {
		return parentMissing()
	}
	lineage, err := lockedLineage(ctx, tx, parent)
	if err != nil {
		return err
	}
	if len(lineage) == 0 {
		return parentMissing()
	}
	return checkPlacement(ctx, tx, draft.Record.ID, lineage)
}

func checkPlacement(ctx context.Context, tx *database.Tx, company string, lineage []string) error {
	if slices.Contains(lineage, company) {
		return cycle()
	}
	height, err := lockedHeight(ctx, tx, company)
	if err != nil {
		return err
	}
	if len(lineage)+1+height > deepest {
		return misplaced(codeTooDeep, "a company group can have at most 10 levels")
	}
	return nil
}

func move(ctx context.Context, tx *database.Tx, companies []string, from, to *string) error {
	if len(companies) == 0 {
		return nil
	}
	if err := setParent(ctx, tx, companies, to); err != nil {
		return err
	}
	for _, company := range companies {
		changes := []change.Field{{Field: parentField, Old: optional(from), New: optional(to)}}
		err := change.Record(ctx, tx, change.Mutation{Record: &change.Ref{Type: kind, ID: company}, Type: eventUpdated, Payload: records.ChangesPayload(changes), Changes: changes})
		if err != nil {
			return err
		}
	}
	return nil
}

func optional(id *string) any {
	if id == nil {
		return nil
	}
	return *id
}

func reparent(ctx context.Context, tx *database.Tx, from string, to *string) ([]string, error) {
	children, err := childrenOf(ctx, tx, from)
	if err != nil {
		return nil, err
	}
	children = slices.DeleteFunc(children, func(child string) bool { return to != nil && child == *to })
	if len(children) == 0 {
		return nil, nil
	}
	if to != nil {
		lineage, err := lockedLineage(ctx, tx, *to)
		if err != nil {
			return nil, err
		}
		for _, child := range children {
			if err := checkPlacement(ctx, tx, child, lineage); err != nil {
				return nil, err
			}
		}
	}
	return children, move(ctx, tx, children, &from, to)
}

func detachChildren(ctx context.Context, tx *database.Tx, write *record.Write) error {
	var above *string
	if parent, placed := write.Values[parentField].(string); placed {
		above = &parent
	}
	children, err := reparent(ctx, tx, write.Record.ID, above)
	if err != nil || len(children) == 0 {
		return err
	}
	return markDetached(ctx, tx, children, write.Record.ID)
}

func reattachChildren(ctx context.Context, tx *database.Tx, company string) error {
	placed, err := lockedParent(ctx, tx, company)
	if err != nil || placed == nil {
		return err
	}
	parent := *placed
	candidates, err := detachedChildren(ctx, tx, company, parent)
	if err != nil {
		return err
	}
	var returned []string
	if len(candidates) > 0 {
		lineage, err := lockedLineage(ctx, tx, company)
		if err != nil {
			return err
		}
		for _, child := range candidates {
			err := checkPlacement(ctx, tx, child, lineage)
			switch {
			case err == nil:
				returned = append(returned, child)
			case !fault.Is(err, codeCycle) && !fault.Is(err, codeTooDeep):
				return err
			}
		}
	}
	if err := clearDetached(ctx, tx, company); err != nil {
		return err
	}
	return move(ctx, tx, returned, parent, &company)
}
