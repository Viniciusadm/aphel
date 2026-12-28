package workflow

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/workflow"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const (
	itemChecked   = "workflow.checklist_item_checked"
	itemUnchecked = "workflow.checklist_item_unchecked"

	codeItemNotFound   = "checklist_item_not_found"
	codeRecordNotFound = "record_not_found"

	checklistPrefix = "checklist."
)

type personView struct {
	ID   string  `json:"id"`
	Name *string `json:"display_name"`
}

type recordItemView struct {
	itemView
	Done   bool          `json:"done"`
	DoneBy *personView   `json:"done_by"`
	DoneAt *clock.Moment `json:"done_at"`
}

type checklistView struct {
	RecordType string           `json:"record_type"`
	RecordID   string           `json:"record_id"`
	StageID    string           `json:"stage_id"`
	StageName  string           `json:"stage_name"`
	Guidance   string           `json:"guidance"`
	Items      []recordItemView `json:"items"`
	Pending    int              `json:"required_pending"`
}

type CheckRequest struct {
	Done bool `json:"done"`
}

type located struct {
	subject change.Ref
	place   *contract.Location
}

func recordMissing() error {
	return fault.New(fault.NotFound, codeRecordNotFound, "record was not found")
}

func itemMissing() error {
	return fault.New(fault.NotFound, codeItemNotFound, "checklist item was not found")
}

func stagedEntity(ctx context.Context, recordType string) (*record.Entity, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	return registry.Require(recordType)
}

func locate(ctx context.Context, entity *record.Entity, permission access.Permission, written string) (*located, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(permission); err != nil {
		return nil, err
	}
	id, err := parsed(written, recordMissing())
	if err != nil {
		return nil, err
	}
	visible, err := query.Allows(ctx, entity, permission, id)
	if err != nil {
		return nil, err
	}
	if !visible {
		return nil, recordMissing()
	}
	place, err := contract.LocationOf(ctx, entity.Type, id)
	if err == nil && place == nil {
		place, err = writtenPlace(ctx, entity, id)
	}
	return &located{entity.Ref(id), place}, err
}

func writtenPlace(ctx context.Context, entity *record.Entity, id string) (*contract.Location, error) {
	mapping, staged := contract.MappingOf(entity)
	if !staged {
		return nil, recordMissing()
	}
	snapshot, err := records.Read(ctx, entity, id)
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		return nil, recordMissing()
	}
	value := func(key string) string {
		written, given := snapshot.Values[key]
		if !given {
			written = snapshot.Custom[key]
		}
		return idIn(written)
	}
	place := &contract.Location{PipelineID: value(mapping.PipelineField), StageID: value(mapping.StageField)}
	if place.PipelineID == "" || place.StageID == "" {
		return nil, recordMissing()
	}
	return place, nil
}

func idIn(value any) string {
	text, _ := value.(string)
	id, _ := clock.ParseID(text)
	return id
}

func showChecklist(ctx context.Context, recordType, recordID string) (*checklistView, error) {
	entity, err := stagedEntity(ctx, recordType)
	if err != nil {
		return nil, err
	}
	found, err := locate(ctx, entity, entity.Read, recordID)
	if err != nil {
		return nil, err
	}
	return found.checklist(ctx)
}

func (l *located) checklist(ctx context.Context) (*checklistView, error) {
	guidance, err := loadGuidance(ctx, l.place.StageID)
	if err != nil {
		return nil, err
	}
	done, err := progressOf(ctx, l.subject)
	if err != nil {
		return nil, err
	}
	view := &checklistView{
		RecordType: l.subject.Type, RecordID: l.subject.ID, StageID: guidance.stage.ID, StageName: guidance.stage.Name,
		Guidance: guidance.words(), Items: make([]recordItemView, len(guidance.items)),
	}
	for index := range guidance.items {
		item := recordItemView{itemView: guidance.items[index].view()}
		if entry, checked := done[item.ID]; checked {
			item.Done, item.DoneAt = true, &entry.at
			if entry.by != nil {
				item.DoneBy = &personView{*entry.by, entry.byName}
			}
		} else if item.Required {
			view.Pending++
		}
		view.Items[index] = item
	}
	return view, nil
}

func checkItem(ctx context.Context, recordType, recordID, itemID string, done bool) (*checklistView, error) {
	entity, err := stagedEntity(ctx, recordType)
	if err != nil {
		return nil, err
	}
	permission := entity.Action("update")
	if permission == "" {
		return nil, recordMissing()
	}
	found, err := locate(ctx, entity, permission, recordID)
	if err != nil {
		return nil, err
	}
	item, stage, err := found.item(ctx, itemID)
	if err != nil {
		return nil, err
	}
	known, err := progressOf(ctx, found.subject)
	if err != nil {
		return nil, err
	}
	if _, checked := known[item.ID]; checked != done {
		if err := found.mark(ctx, item, stage, done); err != nil {
			return nil, err
		}
	}
	return found.checklist(ctx)
}

func (l *located) item(ctx context.Context, written string) (*checklistItem, *contract.PipelineStage, error) {
	id, err := parsed(written, itemMissing())
	if err != nil {
		return nil, nil, err
	}
	item, err := itemByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if item == nil {
		return nil, nil, itemMissing()
	}
	stage, err := stageByID(ctx, item.StageID)
	if err == nil && (stage == nil || stage.PipelineID != l.place.PipelineID) {
		err = itemMissing()
	}
	return item, stage, err
}

func (l *located) mark(ctx context.Context, item *checklistItem, stage *contract.PipelineStage, done bool) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	event := itemUnchecked
	if done {
		event = itemChecked
	}
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if done {
			err = markDone(ctx, tx, l.subject, item.ID, scope.UserID)
		} else {
			err = markPending(ctx, tx, l.subject, item.ID)
		}
		if err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &l.subject, Type: event, Changes: []change.Field{{Field: checklistPrefix + item.Key, Old: !done, New: done}},
			Payload: map[string]any{
				"item": map[string]any{"id": item.ID, "key": item.Key, "label": item.Label, "required": item.Required}, "stage": placeOf(stage), "done": done,
			},
		})
	})
}
