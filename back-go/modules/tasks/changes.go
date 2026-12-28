package tasks

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/tasks"
	"aphel/module"
	"aphel/record"
)

const (
	eventCreated   = "activity.created"
	eventUpdated   = "activity.updated"
	eventCompleted = "activity.completed"
	eventReopened  = "activity.reopened"
	eventDeleted   = "activity.deleted"
)

func number(value any) (decimal.Decimal, bool) {
	switch known := value.(type) {
	case float64:
		return decimal.NewFromFloat(known), true
	case int64:
		return decimal.NewFromInt(known), true
	case int:
		return decimal.NewFromInt(int64(known)), true
	case json.Number:
		found, err := decimal.NewFromString(known.String())
		return found, err == nil
	}
	return decimal.Zero, false
}

func minutesOf(values record.Values) *int64 {
	found, known := number(values[durationField])
	if !known {
		return nil
	}
	minutes := found.IntPart()
	return &minutes
}

func storedCoordinate(value any) any {
	found, known := number(value)
	if !known {
		return nil
	}
	return found.StringFixed(coordinateScale)
}

func exact(value decimal.Decimal) string { return value.StringFixed(max(-value.Exponent(), 0)) }

func (d *details) coordinates(values record.Values) map[string]any {
	if d.place != nil {
		return map[string]any{placeFields[0]: exact(d.place.latitude), placeFields[1]: exact(d.place.longitude)}
	}
	return map[string]any{placeFields[0]: storedCoordinate(values[placeFields[0]]), placeFields[1]: storedCoordinate(values[placeFields[1]])}
}

func (s *state) linkNames() any {
	if s == nil {
		return nil
	}
	names := []string{}
	for _, link := range s.links {
		names = append(names, link.RecordType+":"+link.RecordID)
	}
	return names
}

func (s *state) reminderMinutes() any {
	if s == nil || s.reminder == nil {
		return nil
	}
	return *s.reminder
}

func (d *details) describe(changes []change.Field, before, after *state) []change.Field {
	var system, custom []change.Field
	for _, changed := range changes {
		switch {
		case customKey(changed.Field):
			custom = append(custom, changed)
			continue
		case changed.Field == placeFields[0] || changed.Field == placeFields[1]:
			changed.Old = storedCoordinate(changed.Old)
			if changed.New != nil {
				changed.New = d.coordinates(record.Values{changed.Field: changed.New})[changed.Field]
			}
		}
		system = append(system, changed)
	}
	for _, added := range []change.Field{
		{Field: linksField, Old: before.linkNames(), New: after.linkNames()},
		{Field: reminderField, Old: before.reminderMinutes(), New: after.reminderMinutes()},
	} {
		if !reflect.DeepEqual(added.Old, added.New) {
			system = append(system, added)
		}
	}
	slices.SortStableFunc(system, func(left, right change.Field) int { return strings.Compare(left.Field, right.Field) })
	if d.rule != nil {
		system = append(system, *d.rule)
	}
	return append(system, custom...)
}

func payloadOf(verb string, write *record.Write) any {
	known, values := write.Extra.(*details), write.Values
	var location any
	if values[placeFields[0]] != nil && values[placeFields[3]] != nil {
		coordinates := known.coordinates(values)
		location = map[string]any{
			"latitude": coordinates[placeFields[0]], "longitude": coordinates[placeFields[1]],
			"accuracy_m": values[placeFields[2]], "captured_at": values[placeFields[3]],
		}
	}
	var seriesID any
	if known.after.occurrence != nil {
		seriesID = known.after.occurrence.seriesID
	}
	content := map[string]any{
		"title": values[titleField], "status": values[statusField], "priority": values[priorityField], typeField: values[typeField],
		"activity_type_key": known.after.kind.Key, ownerField: values[ownerField], recordTypeField: values[recordTypeField], recordIDField: values[recordIDField],
		"links": append([]tasks.Link{}, known.after.links...), dueField: values[dueField], completedField: values[completedField],
		"recurrence_id": seriesID, "location": location, "occurred_at": clock.Text(clock.Now()),
	}
	if write.Mode == record.Updating && verb != "deleted" {
		content["changes"] = append([]change.Field{}, write.Changes...)
	}
	return content
}

type completion struct {
	draft *record.Draft
	*details
}

func hookView(values record.Values, known *state) map[string]any {
	view := map[string]any{"record": nil, "links": append([]tasks.Link{}, known.links...)}
	for _, key := range []string{titleField, typeField, statusField, priorityField, dueField, completedField, ownerField, durationField, descriptionField} {
		view[key] = values[key]
	}
	if values[recordTypeField] != nil {
		view["record"] = map[string]any{recordTypeField: values[recordTypeField], recordIDField: values[recordIDField]}
	}
	return view
}

var completingHook = &module.Hook[completion]{
	Key: "activity.completing", Args: "CompletingActivity", Kind: module.Veto, Description: "Before an activity is completed; an error blocks it",
}

var completingForPlugins = completingHook.Forward(module.Forwarding[completion]{
	Hook: module.PluginHook{
		Key: completingHook.Key, RecordType: kind, Kind: module.Veto,
		Description: "Before an activity is completed; values: { activity, previous, type_key }. An error blocks it",
	},
	RecordID: func(c *completion) string { return c.draft.Record.ID },
	Values: func(c *completion) any {
		current := hookView(c.draft.Values, &c.after)
		current["id"] = c.draft.Record.ID
		return map[string]any{"activity": current, "previous": hookView(c.draft.Before.Values, &c.before), "type_key": c.after.kind.Key}
	},
})
