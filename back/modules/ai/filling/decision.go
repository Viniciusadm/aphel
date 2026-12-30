package filling

import (
	"context"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/aifields"
	"aphel/database"
	"aphel/fault"
	"aphel/records"
	"aphel/tenant"
	"aphel/text"
)

const (
	applied   = "applied"
	proposed  = "suggested"
	accepted  = "accepted"
	corrected = "corrected"
	dismissed = "dismissed"
	notFound  = "not_found"

	codeNoDecision = "ai_fields_decision_not_found"
	codeClosed     = "ai_fields_decision_closed"
	codeEmpty      = "ai_fields_decision_empty"
	scannedAtOnce  = 100
	mostScanned    = 2_000
)

type run struct {
	ID          string  `db:"id,key"`
	Type        string  `db:"record_type"`
	RecordID    string  `db:"record_id"`
	Trigger     string  `db:"trigger_kind"`
	Input       string  `db:"input_text"`
	Model       *string `db:"model"`
	Status      string  `db:"status"`
	Error       *string `db:"error"`
	RequestedBy *string `db:"requested_by"`
}

type decision struct {
	ID         string        `db:"id,key" json:"id"`
	Run        string        `db:"run_id" json:"-"`
	Type       string        `db:"record_type" json:"record_type"`
	RecordID   string        `db:"record_id" json:"record_id"`
	TypeLabel  *string       `json:"record_label"`
	Field      string        `db:"field_key" json:"field_key"`
	Label      string        `json:"field_label"`
	Kind       aifields.Kind `db:"kind" json:"kind"`
	Value      any           `db:"value" json:"value"`
	ValueLabel *string       `db:"value_label" json:"value_label"`
	Confidence int           `db:"confidence" json:"confidence"`
	Threshold  int           `db:"threshold" json:"threshold"`
	Rationale  *string       `db:"rationale" json:"rationale"`
	Input      *string       `json:"input_text"`
	Status     string        `db:"status" json:"status"`
	Model      string        `db:"model" json:"model"`
	CallID     *string       `db:"call_id" json:"call_id"`
	ResolvedBy *string       `db:"resolved_by" json:"-"`
	ResolvedAt *clock.Exact  `db:"resolved_at" json:"resolved_at"`
	CreatedAt  clock.Exact   `db:"created_at" json:"created_at"`
}

func (d *decision) ref() change.Ref { return change.Ref{Type: d.Type, ID: d.RecordID} }

func suggestions(ctx context.Context, kind string, limit int) ([]decision, error) {
	known, err := newLabels(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found := []decision{}
	for offset := 0; len(found) < limit && offset < mostScanned; offset += scannedAtOnce {
		batch, err := suggestedDecisions(ctx, db, kind, offset, scannedAtOnce)
		if err != nil {
			return nil, err
		}
		readable, err := known.readable(ctx, batch)
		if err != nil {
			return nil, err
		}
		found = append(found, readable[:min(len(readable), limit-len(found))]...)
		if len(batch) < scannedAtOnce {
			break
		}
	}
	return found, known.readTexts(ctx, db, found)
}

func (l *labels) readable(ctx context.Context, batch []decision) ([]decision, error) {
	ids := map[string][]string{}
	for index := range batch {
		waiting := &batch[index]
		if entity := l.registry.Find(waiting.Type); entity != nil && !entity.Has(aifields.OwnReview) {
			ids[waiting.Type] = append(ids[waiting.Type], waiting.RecordID)
		}
	}
	titles := make(map[string]map[string]*string, len(ids))
	for kind, wanted := range ids {
		found, err := titlesOf(ctx, kind, wanted)
		if err != nil && !fault.Forbids(err) {
			return nil, err
		}
		titles[kind] = found
	}
	var readable []decision
	for _, waiting := range batch {
		title, visible := titles[waiting.Type][waiting.RecordID]
		if !visible {
			continue
		}
		waiting.TypeLabel, waiting.Label = title, l.field(ctx, waiting.Type, waiting.Field)
		readable = append(readable, waiting)
	}
	return readable, nil
}

func (l *labels) readTexts(ctx context.Context, q database.Querier, found []decision) error {
	var runs []string
	for index := range found {
		runs = append(runs, found[index].Run)
	}
	texts, err := textsRead(ctx, q, runs)
	for index := range found {
		if input := strings.TrimSpace(texts[found[index].Run]); input != "" {
			input = text.Truncate(input, longestText)
			found[index].Input = &input
		}
	}
	return err
}

func latest(ctx context.Context, kind, id string) ([]decision, error) {
	subject, err := records.Accessible(ctx, kind, id, records.Reading)
	if err != nil {
		return nil, err
	}
	known, err := newLabels(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := decisionsOf(ctx, subject)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	found := []decision{}
	for _, made := range stored {
		if !seen[made.Field] {
			seen[made.Field] = true
			made.Label = known.field(ctx, made.Type, made.Field)
			found = append(found, made)
		}
	}
	return found, nil
}

func openSuggestion(ctx context.Context, written string) (*decision, error) {
	missing := fault.New(fault.NotFound, codeNoDecision, "AI suggestion not found")
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, missing
	}
	found, err := findDecision(ctx, id)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, missing
	}
	if _, err := records.Accessible(ctx, found.Type, found.RecordID, records.Updating); err != nil {
		return nil, missing
	}
	if found.Status != proposed {
		return nil, fault.New(fault.Conflict, codeClosed, "this AI suggestion was already handled; reload the page to see the current value")
	}
	return found, nil
}

func (d *decision) close(ctx context.Context, tx *database.Tx, status, event string, required bool) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	now := clock.Now()
	resolved, err := resolve(ctx, tx, d.ID, proposed, status, scope.UserID, now)
	if err != nil || required && !resolved {
		return err
	}
	subject := d.ref()
	d.Status, d.ResolvedBy, d.ResolvedAt = status, &scope.UserID, clock.OptionalExact(&now)
	return change.Record(ctx, tx, change.Mutation{
		Record: &subject, Type: event, Payload: map[string]any{"decision_id": d.ID, "field": d.Field},
		Changes: []change.Field{{Field: d.Field, Old: map[string]any{"value": d.ValueLabel, "status": proposed}, New: map[string]any{"status": status}}},
	})
}

func (d *decision) labelled(ctx context.Context) (*decision, error) {
	known, err := newLabels(ctx)
	if err == nil {
		d.Label = known.field(ctx, d.Type, d.Field)
	}
	return d, err
}

func accept(ctx context.Context, id string) (*decision, error) {
	waiting, err := openSuggestion(ctx, id)
	if err != nil {
		return nil, err
	}
	if waiting.Value == nil {
		return nil, refused(codeEmpty, "the AI did not find a value", waiting.Field, "choose the value yourself in the record")
	}
	if err := writeValues(ctx, waiting.ref(), map[string]any{waiting.Field: waiting.Value}); err != nil {
		return nil, err
	}
	updated, err := findDecision(ctx, waiting.ID)
	if err != nil {
		return nil, err
	}
	if updated == nil {
		updated = waiting
	}
	if updated.Status != proposed {
		return updated.labelled(ctx)
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return updated.close(ctx, tx, accepted, "ai_fields.suggestion_accepted", true)
	}); err != nil {
		return nil, err
	}
	return updated.labelled(ctx)
}

func dismiss(ctx context.Context, id string) (*decision, error) {
	waiting, err := openSuggestion(ctx, id)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return waiting.close(ctx, tx, dismissed, "ai_fields.suggestion_dismissed", false)
	}); err != nil {
		return nil, err
	}
	return waiting.labelled(ctx)
}
