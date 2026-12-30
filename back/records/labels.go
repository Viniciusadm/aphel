package records

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

const (
	mostLabels  = 1000
	labelsAtOne = 100
)

type Label struct {
	Title *string
	Code  *string
}

func (l Label) Display() *string {
	if l.Title == nil || l.Code == nil {
		return l.Title
	}
	joined := *l.Code + " · " + *l.Title
	return &joined
}

func Labels(ctx context.Context, kind string, ids []string) (map[string]Label, error) {
	if len(ids) > mostLabels {
		return nil, fault.New(fault.Validation, "", "at most 1000 record labels may be requested")
	}
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	labels := make(map[string]Label, len(ids))
	if !enabled || !scope.Has(entity.Read) {
		return labels, nil
	}
	visible, err := visibleAmong(ctx, entity, ids)
	if err != nil || len(visible) == 0 {
		return labels, err
	}
	set, err := fields.VisibleTo(ctx, scope, entity)
	if err != nil {
		return nil, err
	}
	return labels, name(ctx, set, visible, labels)
}

func LabelsOf(ctx context.Context, subjects []change.Ref) (map[change.Ref]Label, error) {
	ids := map[string][]string{}
	for _, subject := range subjects {
		if !slices.Contains(ids[subject.Type], subject.ID) {
			ids[subject.Type] = append(ids[subject.Type], subject.ID)
		}
	}
	named := make(map[change.Ref]Label, len(subjects))
	for _, kind := range slices.Sorted(maps.Keys(ids)) {
		labels, err := Labels(ctx, kind, ids[kind])
		if err != nil {
			return nil, err
		}
		for id, label := range labels {
			named[change.Ref{Type: kind, ID: id}] = label
		}
	}
	return named, nil
}

func visibleAmong(ctx context.Context, entity *record.Entity, ids []string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	var visible []string
	for start := 0; start < len(ids); start += labelsAtOne {
		found, err := query.Among(ctx, db, entity, ids[start:min(start+labelsAtOne, len(ids))])
		if err != nil {
			return nil, err
		}
		visible = append(visible, found...)
	}
	return visible, nil
}

func name(ctx context.Context, set *fields.Set, ids []string, labels map[string]Label) error {
	code, title := codeOf(set), titleOf(set)
	named := func(known *record.Field) bool {
		return title != nil && known.Key == title.Key || code != nil && code.System != nil && known.Key == code.Key
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	system := map[string]record.Values{}
	if len(selected(set.Entity, named)) > 0 {
		if system, err = systemValues(ctx, db, set.Entity, ids, named, ""); err != nil {
			return err
		}
	}
	custom, err := customCodes(ctx, db, set, code, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		var label Label
		if title != nil {
			if written, ok := system[id][title.Key].(string); ok {
				label.Title = &written
			}
		}
		if code != nil {
			label.Code = codeText(system[id][code.Key])
			if code.Custom() {
				label.Code = codeText(custom[id][code.Key])
			}
		}
		labels[id] = label
	}
	return nil
}

func codeOf(set *fields.Set) *fields.Resolved {
	for index := range set.Fields {
		if known := &set.Fields[index]; known.Config.TitleCode && known.Usable() {
			return known
		}
	}
	return nil
}

func titleOf(set *fields.Set) *fields.Resolved {
	if known := set.Find(set.Entity.Title); known != nil && known.System != nil && known.Access != fields.Hidden {
		return known
	}
	return nil
}

func customCodes(ctx context.Context, q database.Querier, set *fields.Set, code *fields.Resolved, ids []string) (map[string]record.Values, error) {
	if code == nil || !code.Custom() {
		return nil, nil
	}
	only := &fields.Set{Entity: set.Entity, Fields: []fields.Resolved{*code}}
	return only.Values(ctx, q, ids)
}

func codeText(value any) *string {
	var written string
	switch value := value.(type) {
	case nil, bool, []any, map[string]any:
		return nil
	case string:
		written = strings.TrimSpace(value)
	default:
		content, err := json.Marshal(value)
		if err != nil {
			return nil
		}
		written = string(content)
	}
	if written == "" {
		return nil
	}
	return &written
}
