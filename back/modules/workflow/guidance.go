package workflow

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/configuration"
	contract "aphel/contracts/workflow"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
)

const (
	guidanceUpdated = "pipeline.stage_guidance_updated"

	longestGuidance = 20_000
	longestItem     = 200
	mostItems       = 30
)

var (
	guidanceProblem = fmt.Sprintf("must have at most %d characters", longestGuidance)
	itemProblem     = fmt.Sprintf("must have between 1 and %d characters", longestItem)
	itemsProblem    = fmt.Sprintf("can have at most %d items", mostItems)
)

type itemView struct {
	ID       string `json:"id"`
	Key      string `json:"key"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
	Position int    `json:"position"`
}

type guidanceView struct {
	StageID    string        `json:"stage_id"`
	PipelineID string        `json:"pipeline_id"`
	StageName  string        `json:"stage_name"`
	Guidance   string        `json:"guidance"`
	Items      []itemView    `json:"items"`
	UpdatedBy  *string       `json:"updated_by"`
	UpdatedAt  *clock.Moment `json:"updated_at"`
}

type stageGuidance struct {
	stage *contract.PipelineStage
	text  *guidanceText
	items []checklistItem
}

type ItemRequest struct {
	ID       *string `json:"id"`
	Key      *string `json:"key"`
	Label    string  `json:"label"`
	Required bool    `json:"required,default"`
}

type GuidanceRequest struct {
	Guidance *string        `json:"guidance"`
	Items    *[]ItemRequest `json:"items"`
}

func (i *checklistItem) view() itemView {
	return itemView{i.ID, i.Key, i.Label, i.Required, i.Position}
}

func (i *checklistItem) snapshot() map[string]any {
	return map[string]any{"key": i.Key, "label": i.Label, "required": i.Required, "position": i.Position}
}

func snapshots(items []checklistItem) []map[string]any {
	written := make([]map[string]any, len(items))
	for index := range items {
		written[index] = items[index].snapshot()
	}
	return written
}

func (i *checklistItem) same(other *checklistItem) bool {
	return i.Key == other.Key && i.Label == other.Label && i.Required == other.Required && i.Position == other.Position
}

func (g *stageGuidance) words() string {
	if g.text == nil {
		return ""
	}
	return g.text.Guidance
}

func (g *stageGuidance) view() *guidanceView {
	view := &guidanceView{StageID: g.stage.ID, PipelineID: g.stage.PipelineID, StageName: g.stage.Name, Guidance: g.words(), Items: make([]itemView, len(g.items))}
	for index := range g.items {
		view.Items[index] = g.items[index].view()
	}
	if g.text != nil {
		view.UpdatedBy, view.UpdatedAt = g.text.UpdatedBy, &g.text.UpdatedAt
	}
	return view
}

func placeOf(stage *contract.PipelineStage) map[string]any {
	return map[string]any{"id": stage.ID, "name": stage.Name, "pipeline_id": stage.PipelineID}
}

func loadGuidance(ctx context.Context, written string) (*stageGuidance, error) {
	id, err := parsed(written, stageMissing())
	if err != nil {
		return nil, err
	}
	stage, err := stageByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if stage == nil {
		return nil, stageMissing()
	}
	found := &stageGuidance{stage: stage}
	if found.text, err = guidanceOf(ctx, id); err != nil {
		return nil, err
	}
	found.items, err = itemsOf(ctx, id)
	return found, err
}

func showGuidance(ctx context.Context, stageID string) (*guidanceView, error) {
	if err := access.Require(ctx, canRead); err != nil {
		return nil, err
	}
	found, err := loadGuidance(ctx, stageID)
	if err != nil {
		return nil, err
	}
	return found.view(), nil
}

func updateGuidance(ctx context.Context, stageID string, expected *time.Time, request GuidanceRequest) (*guidanceView, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(access.SettingsManage); err != nil {
		return nil, err
	}
	current, err := loadGuidance(ctx, stageID)
	if err != nil {
		return nil, err
	}
	if current.text != nil {
		if err := crud.CheckVersion(expected, current.text.UpdatedAt.Time); err != nil {
			return nil, err
		}
	}
	proposed, err := current.edited(&request, scope.UserID)
	if err != nil {
		return nil, err
	}
	changes := current.changes(proposed)
	if len(changes) == 0 && current.text != nil {
		return current.view(), nil
	}
	return proposed.view(), transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := current.store(ctx, tx, proposed); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: stageRef(current.stage.ID), Type: guidanceUpdated, Changes: changes,
			Payload: map[string]any{"changes": append([]change.Field{}, changes...), "stage": placeOf(current.stage)},
		})
	})
}

func (g *stageGuidance) edited(request *GuidanceRequest, userID string) (*stageGuidance, error) {
	now := clock.Moment{Time: clock.Now()}
	proposed := &stageGuidance{stage: g.stage, items: g.items, text: &guidanceText{
		StageID: g.stage.ID, Guidance: g.words(), UpdatedBy: &userID, CreatedAt: now, UpdatedAt: now,
	}}
	if request.Guidance != nil {
		proposed.text.Guidance = strings.TrimSpace(*request.Guidance)
	}
	var problems fault.Problems
	if utf8.RuneCountInString(proposed.text.Guidance) > longestGuidance {
		problems.Check("guidance", guidanceProblem)
	}
	if request.Items != nil {
		proposed.items = planItems(g.stage.ID, g.items, *request.Items, now, &problems)
	}
	return proposed, problems.Failure("invalid stage guidance")
}

func (g *stageGuidance) changes(proposed *stageGuidance) []change.Field {
	var changes []change.Field
	if g.words() != proposed.words() {
		changes = append(changes, change.Field{Field: "guidance", Old: g.words(), New: proposed.words()})
	}
	if !slices.EqualFunc(g.items, proposed.items, func(left, right checklistItem) bool { return left.same(&right) }) {
		changes = append(changes, change.Field{Field: "items", Old: snapshots(g.items), New: snapshots(proposed.items)})
	}
	return changes
}

func (g *stageGuidance) store(ctx context.Context, tx *database.Tx, proposed *stageGuidance) error {
	if err := saveGuidance(ctx, tx, proposed.text); err != nil {
		return err
	}
	for index := range g.items {
		if itemWith(proposed.items, g.items[index].ID) != nil {
			continue
		}
		if err := checklists.Delete(ctx, tx, &g.items[index]); err != nil {
			return err
		}
	}
	for index := range proposed.items {
		item := &proposed.items[index]
		write := checklists.Insert
		if known := itemWith(g.items, item.ID); known != nil {
			if known.same(item) {
				continue
			}
			write = checklists.Update
		}
		if err := write(ctx, tx, item); err != nil {
			return err
		}
	}
	return nil
}

func itemWith(items []checklistItem, id string) *checklistItem {
	return found(items, func(item *checklistItem) bool { return item.ID == id })
}

func itemKeyed(items []checklistItem, key string) *checklistItem {
	return found(items, func(item *checklistItem) bool { return item.Key == key })
}

func found[T any](items []T, matches func(*T) bool) *T {
	for index := range items {
		if matches(&items[index]) {
			return &items[index]
		}
	}
	return nil
}

func planItems(stageID string, current []checklistItem, written []ItemRequest, now clock.Moment, problems *fault.Problems) []checklistItem {
	if len(written) > mostItems {
		problems.Check("items", itemsProblem)
		return current
	}
	kept := map[string]bool{}
	for index := range written {
		kept[written[index].id()] = true
	}
	taken, used := map[string]bool{}, map[string]bool{}
	items := make([]checklistItem, len(written))
	for index := range written {
		entry, path := &written[index], "items."+strconv.Itoa(index)
		label := strings.TrimSpace(entry.Label)
		if !validItemLabel(label) {
			problems.Check(path+".label", itemProblem)
		}
		item := checklistItem{ID: clock.NewID(), StageID: stageID, CreatedAt: now}
		if known := entry.match(current); known != nil && !used[known.ID] {
			item, used[known.ID] = *known, true
		}
		if explicit := entry.key(); explicit != "" {
			item.Key = explicit
		} else if item.Key == "" {
			item.Key = freeItemKey(label, func(key string) bool {
				known := itemKeyed(current, key)
				return taken[key] || known != nil && !kept[known.ID]
			})
		}
		switch {
		case !configuration.ValidKey(item.Key):
			problems.Check(path+".key", configuration.KeyShape)
		case taken[item.Key]:
			problems.Check(path+".key", "is used by another item")
		}
		taken[item.Key] = true
		item.Label, item.Required, item.Position, item.UpdatedAt = label, entry.Required, index, now
		items[index] = item
	}
	return items
}

func validItemLabel(label string) bool {
	return label != "" && utf8.RuneCountInString(label) <= longestItem
}

func (r *ItemRequest) id() string {
	if r.ID == nil {
		return ""
	}
	id, _ := clock.ParseID(*r.ID)
	return id
}

func (r *ItemRequest) key() string {
	if r.Key == nil {
		return ""
	}
	return strings.TrimSpace(*r.Key)
}

func (r *ItemRequest) match(current []checklistItem) *checklistItem {
	if id := r.id(); id != "" {
		if known := itemWith(current, id); known != nil {
			return known
		}
	}
	if key := r.key(); key != "" {
		return itemKeyed(current, key)
	}
	return nil
}

func freeItemKey(label string, taken func(string) bool) string {
	base := configuration.KeyFromName(label)
	key := base
	for suffix := 2; taken(key); suffix++ {
		key = base + "_" + strconv.Itoa(suffix)
	}
	return key
}
