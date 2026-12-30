package tasks

import (
	"encoding/json"

	"aphel/contracts/tasks"
	"aphel/fields"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

type linkRequest struct {
	_          payload.Strict
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
}

type reach string

const (
	thisOne   reach = "this"
	following reach = "following"
)

func (reach) Choices() []string { return []string{string(thisOne), string(following)} }

type content struct {
	TypeID      *string                           `json:"activity_type_id"`
	Status      *status                           `json:"status"`
	Priority    *priority                         `json:"priority"`
	DueAt       payload.Optional[string]          `json:"due_at"`
	CompletedAt payload.Optional[string]          `json:"completed_at"`
	OwnerID     payload.Optional[string]          `json:"owner_id"`
	RecordType  payload.Optional[string]          `json:"record_type"`
	RecordID    payload.Optional[string]          `json:"record_id"`
	Links       *[]linkRequest                    `json:"links"`
	Duration    payload.Optional[int64]           `json:"duration_minutes"`
	Description payload.Optional[string]          `json:"description"`
	Location    payload.Optional[locationRequest] `json:"location"`
	Reminder    payload.Optional[int64]           `json:"reminder_minutes_before"`
	Recurrence  payload.Optional[ruleRequest]     `json:"recurrence"`
	Custom      *record.Values                    `json:"custom_fields"`
}

type createRequest struct {
	_     payload.Strict
	Title string `json:"title"`
	content
}

type updateRequest struct {
	_       payload.Strict
	Title   *string `json:"title"`
	ApplyTo *reach  `json:"apply_to"`
	content
}

func put[T any](values record.Values, key string, written payload.Optional[T]) {
	switch {
	case !written.Set:
	case written.Value == nil:
		values[key] = nil
	default:
		values[key] = *written.Value
	}
}

func (c *content) input() *records.Input {
	values := record.Values{}
	if c.TypeID != nil {
		values[typeField] = *c.TypeID
	}
	if c.Status != nil {
		values[statusField] = string(*c.Status)
	}
	if c.Priority != nil {
		values[priorityField] = string(*c.Priority)
	}
	put(values, dueField, c.DueAt)
	put(values, completedField, c.CompletedAt)
	put(values, ownerField, c.OwnerID)
	put(values, recordTypeField, c.RecordType)
	put(values, recordIDField, c.RecordID)
	put(values, durationField, c.Duration)
	put(values, descriptionField, c.Description)
	if c.Location.Set {
		for _, key := range placeFields {
			values[key] = nil
		}
	}
	extra := &details{location: c.Location, reminder: c.Reminder, recurrence: c.Recurrence}
	if c.Links != nil {
		links := make([]tasks.Link, len(*c.Links))
		for index, link := range *c.Links {
			links[index] = tasks.Link{RecordType: link.RecordType, RecordID: link.RecordID}
		}
		extra.links = &links
	}
	custom := record.Values{}
	if c.Custom != nil {
		custom = *c.Custom
	}
	return &records.Input{Values: values, Custom: custom, Extra: extra}
}

func (r *createRequest) input() *records.Input {
	input := r.content.input()
	input.Values[titleField] = r.Title
	if r.OwnerID.Value == nil {
		delete(input.Values, ownerField)
	}
	return input
}

func (r *updateRequest) input() *records.Input {
	input := r.content.input()
	if r.Title != nil {
		input.Values[titleField] = *r.Title
	}
	input.Extra.(*details).following = r.ApplyTo != nil && *r.ApplyTo == following
	return input
}

func readBody(_ *record.Entity, written json.RawMessage) (*records.Input, error) {
	var request updateRequest
	if err := payload.DecodeValues(written, &request, "field values"); err != nil {
		return nil, err
	}
	return request.input(), nil
}

func inputOf(draft *tasks.Draft) *records.Input {
	optional := func(text *string) payload.Optional[string] {
		return payload.Optional[string]{Set: text != nil, Value: text}
	}
	request := createRequest{Title: draft.Title, content: content{
		DueAt: optional(draft.DueAt), CompletedAt: optional(draft.CompletedAt), OwnerID: optional(draft.OwnerID),
		RecordType: optional(draft.RecordType), RecordID: optional(draft.RecordID), Description: optional(draft.Description),
		Duration: payload.Optional[int64]{Set: draft.DurationMinutes != nil, Value: draft.DurationMinutes}, Custom: &draft.Custom,
	}}
	if draft.Location != nil {
		request.Location = payload.Optional[locationRequest]{Set: true, Value: &locationRequest{
			Latitude: draft.Location.Latitude, Longitude: draft.Location.Longitude, Accuracy: draft.Location.Accuracy, CapturedAt: draft.Location.CapturedAt,
		}}
	}
	input := request.input()
	for key, value := range map[string]*string{statusField: draft.Status, priorityField: draft.Priority} {
		if value != nil {
			input.Values[key] = *value
		}
	}
	if draft.TypeID != "" {
		input.Values[typeField] = draft.TypeID
	}
	links := draft.Links
	input.Extra.(*details).links = &links
	if input.Custom == nil {
		input.Custom = record.Values{}
	}
	return input
}

func customKey(key string) bool {
	return len(key) > len(fields.CustomPrefix) && key[:len(fields.CustomPrefix)+1] == fields.CustomPrefix+"."
}
