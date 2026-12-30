package tasks

import (
	"context"
	"maps"
	"slices"

	"aphel/change"
	"aphel/contracts/crm"
	"aphel/contracts/tasks"
	"aphel/contracts/timeline"
	"aphel/fields"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

func (a *activity) subjects() []*timeline.LinkedRecord {
	var found []*timeline.LinkedRecord
	if a.Record != nil {
		found = append(found, a.Record)
	}
	for index := range a.Links {
		found = append(found, &a.Links[index])
	}
	return found
}

func load(ctx context.Context, ids []string) ([]activity, error) {
	found, err := findActivities(ctx, ids)
	if err != nil || len(found) == 0 {
		return found, err
	}
	if err := nameSubjects(ctx, found); err != nil {
		return nil, err
	}
	return found, nameCompanies(ctx, found)
}

func nameSubjects(ctx context.Context, found []activity) error {
	var wanted []change.Ref
	for index := range found {
		for _, subject := range found[index].subjects() {
			wanted = append(wanted, change.Ref{Type: subject.Type, ID: subject.ID})
		}
	}
	labels, err := records.LabelsOf(ctx, wanted)
	if err != nil {
		return err
	}
	for index := range found {
		one := &found[index]
		for _, subject := range one.subjects() {
			label, known := labels[change.Ref{Type: subject.Type, ID: subject.ID}]
			if subject.Title = label.Title; subject == one.Record {
				one.recordShown = known
			}
		}
	}
	return nil
}

func nameCompanies(ctx context.Context, found []activity) error {
	direct := func(subject *timeline.LinkedRecord) bool { return subject.Type == crm.Company }
	pending := map[string][]string{}
	for index := range found {
		subjects := found[index].subjects()
		if slices.ContainsFunc(subjects, direct) {
			continue
		}
		for _, subject := range subjects {
			if !slices.Contains(pending[subject.Type], subject.ID) {
				pending[subject.Type] = append(pending[subject.Type], subject.ID)
			}
		}
	}
	related := map[change.Ref]string{}
	for _, kind := range slices.Sorted(maps.Keys(pending)) {
		known, err := companiesOf(ctx, kind, pending[kind])
		if err != nil {
			return err
		}
		maps.Copy(related, known)
	}
	chosen, wanted := make([]string, len(found)), []change.Ref{}
	for index := range found {
		subjects := found[index].subjects()
		if place := slices.IndexFunc(subjects, direct); place >= 0 {
			chosen[index] = subjects[place].ID
		}
		for _, subject := range subjects {
			if chosen[index] == "" {
				chosen[index] = related[change.Ref{Type: subject.Type, ID: subject.ID}]
			}
		}
		if chosen[index] != "" {
			wanted = append(wanted, change.Ref{Type: crm.Company, ID: chosen[index]})
		}
	}
	labels, err := records.LabelsOf(ctx, wanted)
	for index, id := range chosen {
		if label, known := labels[change.Ref{Type: crm.Company, ID: id}]; known {
			found[index].Company = &tasks.ActivityCompany{ID: id, Name: label.Title, Code: label.Code}
		}
	}
	return err
}

func companiesOf(ctx context.Context, kind string, ids []string) (map[change.Ref]string, error) {
	owner, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil || !enabled {
		return nil, err
	}
	place := slices.IndexFunc(owner.Related, func(related record.Related) bool { return related.Type == crm.Company })
	if place < 0 {
		return nil, nil
	}
	column := owner.Related[place].Column
	set, err := fields.Visible(ctx, owner)
	if err != nil || set.Hides(column) {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	visible, err := query.Among(ctx, db, owner, ids)
	if err != nil || len(visible) == 0 {
		return nil, err
	}
	return relatedIDs(ctx, owner, column, visible)
}

func show(ctx context.Context, _ *record.Entity, ids []string) ([]record.Values, error) {
	found, err := load(ctx, ids)
	if err != nil {
		return nil, err
	}
	return shown(ctx, found)
}

func shown(ctx context.Context, found []activity) ([]record.Values, error) {
	items := make([]record.Values, len(found))
	if len(found) == 0 {
		return items, nil
	}
	if err := fillCustom(ctx, found); err != nil {
		return nil, err
	}
	for index := range found {
		content, err := payload.Encode(found[index].ActivityResponse)
		if err != nil {
			return nil, err
		}
		if err := payload.Decode(content, &items[index]); err != nil {
			return nil, err
		}
	}
	if err := records.Show(ctx, entity, items); err != nil {
		return nil, err
	}
	for _, item := range items {
		hideDetails(item)
	}
	return items, nil
}

func fillCustom(ctx context.Context, found []activity) error {
	set, err := fields.Visible(ctx, entity)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	ids := make([]string, len(found))
	for index := range found {
		ids[index] = found[index].ID
	}
	custom, err := set.Values(ctx, db, ids)
	for index := range found {
		if found[index].Custom = custom[ids[index]]; found[index].Custom == nil {
			found[index].Custom = record.Values{}
		}
	}
	return err
}

func hideDetails(item record.Values) {
	location, known := item["location"].(map[string]any)
	if !known {
		return
	}
	for key, detail := range map[string]string{"location_accuracy_m": "accuracy_m", "location_captured_at": "captured_at"} {
		if _, visible := item[key]; !visible {
			delete(location, detail)
		}
	}
}
