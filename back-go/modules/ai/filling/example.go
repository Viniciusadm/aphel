package filling

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/contracts/aifields"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/payload"
	"aphel/tenant"
	"aphel/text"
)

const (
	Pending  = "pending"
	Approved = "approved"
	Rejected = "rejected"

	exampleKind    = "ai_fields.example"
	codeNoExample  = "ai_fields_example_not_found"
	codeChanged    = "ai_fields_example_changed"
	codeExample    = "ai_fields_invalid_example"
	examplesAtOnce = 200
	examplesShown  = 5
	longestNote    = 500
	longestIndexed = 2_000
)

type Example struct {
	ID           string       `db:"id,key" json:"id"`
	Type         string       `db:"record_type" json:"record_type"`
	RecordID     *string      `json:"record_id"`
	TypeLabel    string       `json:"record_label"`
	Field        string       `db:"field_key" json:"field_key"`
	Label        string       `json:"field_label"`
	Decision     *string      `db:"decision_id" json:"-"`
	Input        string       `db:"input_text" json:"input_text"`
	Given        any          `db:"ai_value" json:"ai_value"`
	GivenLabel   *string      `db:"ai_label" json:"ai_label"`
	Correct      any          `db:"correct_value" json:"correct_value"`
	CorrectLabel *string      `db:"correct_label" json:"correct_label"`
	Note         *string      `db:"note" json:"note"`
	Status       string       `db:"status" json:"status"`
	Version      uint32       `db:"version" json:"version"`
	CreatedBy    *string      `db:"created_by" json:"created_by"`
	ReviewedBy   *string      `db:"reviewed_by" json:"reviewed_by"`
	ReviewedAt   *clock.Exact `db:"reviewed_at" json:"reviewed_at"`
	CreatedAt    clock.Exact  `db:"created_at" json:"created_at"`
	UpdatedAt    clock.Exact  `db:"updated_at" json:"updated_at"`
}

type exampleInput struct {
	_       payload.Strict
	Version uint32  `json:"version"`
	Correct any     `json:"correct_value,default"`
	Note    *string `json:"note"`
}

var exampleVectors = &ai.VectorSource{Collection: aifields.ExamplesTask, Task: aifields.ExamplesTask, Groups: exampleGroups}

func indexed(ctx context.Context) bool {
	models, err := ai.FindGateway(ctx)
	if err != nil {
		return false
	}
	routed, err := models.Routed(ctx, aifields.ExamplesTask)
	return err == nil && routed
}

func similarExamples(ctx context.Context, kind string, targets []target, input string) map[string][]Example {
	keys := make([]string, len(targets))
	for index := range targets {
		keys[index] = targets[index].rule.Field
	}
	approved, err := approvedExamples(ctx, kind, keys, examplesAtOnce)
	if err != nil {
		slog.WarnContext(ctx, "AI field examples could not be read", "error", err)
		return nil
	}
	found := map[string][]Example{}
	for _, example := range approved {
		found[example.Field] = append(found[example.Field], example)
	}
	var searchable *bool
	for key, known := range found {
		if len(known) <= examplesShown {
			continue
		}
		if searchable == nil {
			routed := indexed(ctx)
			searchable = &routed
		}
		found[key] = known[:examplesShown]
		if *searchable {
			if nearest := nearestExamples(ctx, known, input); nearest != nil {
				found[key] = nearest
			}
		}
	}
	return found
}

func nearestExamples(ctx context.Context, known []Example, input string) []Example {
	ids := make([]string, len(known))
	for index := range known {
		ids[index] = known[index].ID
	}
	index, err := ai.FindVectors(ctx)
	var matches []ai.VectorMatch
	if err == nil {
		matches, err = index.Nearest(ctx, ai.VectorQuery{Task: aifields.ExamplesTask, Collection: aifields.ExamplesTask, Text: input, Limit: examplesShown, Groups: ids, Narrowed: true})
	}
	if err != nil {
		slog.InfoContext(ctx, "similar AI field examples by meaning are unavailable, using the latest ones", "error", err)
		return nil
	}
	var nearest []Example
	for _, match := range matches {
		if position := slices.Index(ids, match.Group); position >= 0 {
			nearest = append(nearest, known[position])
		}
	}
	return nearest
}

func (e *Example) group() ai.VectorGroup {
	return ai.VectorGroup{Group: e.ID, Items: []ai.VectorItem{{ID: "text", Text: text.Truncate(e.Input, longestIndexed)}}}
}

func (e *Example) index(ctx context.Context) {
	if !indexed(ctx) {
		return
	}
	index, err := ai.FindVectors(ctx)
	switch {
	case err != nil:
		return
	case e.Status == Approved:
		err = index.Replace(ctx, aifields.ExamplesTask, aifields.ExamplesTask, e.group())
	default:
		err = index.Remove(ctx, aifields.ExamplesTask, e.ID)
	}
	if err != nil {
		slog.WarnContext(ctx, "AI field example could not be indexed", "example", e.ID, "error", err)
	}
}

func exampleGroups(ctx context.Context) ([]ai.VectorGroup, error) {
	var groups []ai.VectorGroup
	for offset := 0; ; offset += examplesAtOnce {
		found, total, err := Examples(ctx, Approved, offset, examplesAtOnce)
		if err != nil {
			return nil, err
		}
		for index := range found {
			groups = append(groups, found[index].group())
		}
		if offset+examplesAtOnce >= total {
			return groups, nil
		}
	}
}

func (e *Example) snapshot() any {
	if e == nil {
		return nil
	}
	return map[string]any{"correct_value": e.Correct, "correct_label": e.CorrectLabel, "note": e.Note, "status": e.Status}
}

func announceExample(ctx context.Context, tx *database.Tx, event string, before, after *Example) error {
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: exampleKind, ID: after.ID}, Type: event, Payload: map[string]any{"record_type": after.Type, "field_key": after.Field, "version": after.Version},
		Changes: []change.Field{{Field: "example", Old: before.snapshot(), New: after.snapshot()}},
	})
}

func createExample(ctx context.Context, tx *database.Tx, example *Example) error {
	if err := keptExamples.Insert(ctx, tx, example); err != nil {
		return err
	}
	return announceExample(ctx, tx, "ai_fields.example_created", nil, example)
}

func VisibleExamples(ctx context.Context, found []Example) ([]Example, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	known, err := newLabels(ctx)
	if err != nil {
		return nil, err
	}
	everything, reached, wanted := map[string]bool{}, map[string]map[string]*string{}, map[string][]string{}
	for index := range found {
		entity := known.registry.Find(found[index].Type)
		if entity == nil {
			everything[found[index].Type] = scope.IsSystem()
			continue
		}
		reach, granted := scope.ReachOf(entity.Read)
		if everything[entity.Type] = granted && reach == access.Organization; granted && !everything[entity.Type] && found[index].RecordID != nil {
			wanted[entity.Type] = append(wanted[entity.Type], *found[index].RecordID)
		}
	}
	for kind, ids := range wanted {
		if reached[kind], err = titlesOf(ctx, kind, ids); err != nil {
			return nil, err
		}
	}
	return slices.DeleteFunc(found, func(example Example) bool {
		if everything[example.Type] || example.RecordID == nil {
			return !everything[example.Type]
		}
		_, visible := reached[example.Type][*example.RecordID]
		return !visible
	}), nil
}

func loadExample(ctx context.Context, written string, version uint32) (*Example, error) {
	missing := fault.New(fault.NotFound, codeNoExample, "example not found")
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, missing
	}
	found, err := findExample(ctx, id)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, missing
	}
	visible, err := VisibleExamples(ctx, []Example{*found})
	switch {
	case err != nil:
		return nil, err
	case len(visible) == 0:
		return nil, missing
	case found.Version != version:
		return nil, exampleChanged()
	}
	return found, nil
}

func exampleChanged() error {
	return fault.New(fault.Conflict, codeChanged, "someone changed this example in the meantime; reload it and try again")
}

func refusedExample(key, problem string) error {
	return refused(codeExample, "invalid example", key, problem)
}

func listExamples(ctx context.Context, status string, offset, limit int) ([]Example, int, error) {
	page, seen := []Example{}, 0
	for scanned := 0; ; scanned += examplesAtOnce {
		found, total, err := Examples(ctx, status, scanned, examplesAtOnce)
		if err != nil {
			return nil, 0, err
		}
		if found, err = VisibleExamples(ctx, found); err != nil {
			return nil, 0, err
		}
		for _, example := range found {
			if seen >= offset && len(page) < limit {
				page = append(page, example)
			}
			seen++
		}
		if scanned+examplesAtOnce >= total {
			return page, seen, LabelExamples(ctx, page)
		}
	}
}

func LabelExamples(ctx context.Context, found []Example) error {
	known, err := newLabels(ctx)
	if err != nil {
		return err
	}
	for index := range found {
		found[index].TypeLabel = known.entity(found[index].Type)
		found[index].Label = known.field(ctx, found[index].Type, found[index].Field)
	}
	return nil
}

func (e *Example) replace(ctx context.Context, before *Example, event string) (*Example, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		saved, err := saveExample(ctx, tx, e)
		if err != nil {
			return err
		}
		if !saved {
			return exampleChanged()
		}
		e.Version++
		return announceExample(ctx, tx, event, before, e)
	}); err != nil {
		return nil, err
	}
	e.index(ctx)
	shown := []Example{*e}
	return &shown[0], LabelExamples(ctx, shown)
}

func editExample(ctx context.Context, id string, input *exampleInput) (*Example, error) {
	before, err := loadExample(ctx, id, input.Version)
	if err != nil {
		return nil, err
	}
	note := written(input.Note)
	if note != nil && len([]rune(*note)) > longestNote {
		return nil, refusedExample("note", fmt.Sprintf("write at most %d characters", longestNote))
	}
	after := *before
	after.Note = note
	if input.Correct != nil {
		if after.CorrectLabel, err = correctLabel(ctx, before, input.Correct); err != nil {
			return nil, err
		}
		after.Correct = input.Correct
	}
	return after.replace(ctx, before, "ai_fields.example_updated")
}

func targetOf(ctx context.Context, kind, key string) (*target, error) {
	rule, err := ruleOf(ctx, kind, key)
	if err != nil || rule == nil {
		return nil, err
	}
	var set *fields.Set
	if _, set, err = fieldsOf(ctx, kind); err != nil {
		return nil, err
	}
	found, err := targetsOf(ctx, set, []Rule{*rule}, localeOf(ctx))
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

func correctLabel(ctx context.Context, example *Example, correct any) (*string, error) {
	known, err := targetOf(ctx, example.Type, example.Field)
	if err != nil {
		return nil, err
	}
	written, textual := correct.(string)
	if known == nil {
		if textual {
			return &written, nil
		}
		return nil, nil
	}
	if known.choices != nil && known.choice(written) == nil {
		return nil, refusedExample("correct_value", "choose one of the options of this field")
	}
	return known.labelFor(ctx, correct), nil
}

func reviewExample(ctx context.Context, id string, version uint32, approve bool) (*Example, error) {
	before, err := loadExample(ctx, id, version)
	if err != nil {
		return nil, err
	}
	if approve && before.Correct == nil {
		return nil, refusedExample("correct_value", "set the correct value before approving")
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	after, event, now := *before, "ai_fields.example_rejected", clock.ExactAt(clock.Now())
	after.Status, after.ReviewedBy, after.ReviewedAt = Rejected, nil, &now
	if approve {
		after.Status, event = Approved, "ai_fields.example_approved"
	}
	if !scope.IsSystem() {
		after.ReviewedBy = &scope.UserID
	}
	return after.replace(ctx, before, event)
}
