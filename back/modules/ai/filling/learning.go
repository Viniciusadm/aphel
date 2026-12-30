package filling

import (
	"context"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/aifields"
	"aphel/database"
	"aphel/jobs"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
)

const FillJob = "ai_fields.fill"

var hooks = &record.Hooks{
	Priority: module.UsualPriority + 50,
	Saved:    afterSave,
	Purged: func(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
		return forget(ctx, tx, subject)
	},
}

func isAI(scope *access.Scope) bool {
	return scope.Service != nil && scope.Service.Kind == aifields.ActorKind && scope.Service.ID == aifields.ActorID
}

func isPerson(scope *access.Scope) bool { return !scope.IsSystem() && scope.Service == nil }

func actingAsAI(ctx context.Context) context.Context {
	return access.With(ctx, access.System().ActingAs(aifields.ActorKind, aifields.ActorID))
}

func (c *command) job() jobs.Job {
	return jobs.Job{Kind: FillJob, Payload: c, UniqueKey: FillJob + ":" + c.Type + ":" + c.RecordID + ":" + c.Trigger}
}

func afterSave(ctx context.Context, tx *database.Tx, saved *record.Write) error {
	scope, err := access.From(ctx)
	if err != nil || isAI(scope) {
		return err
	}
	person := isPerson(scope)
	if saved.Mode == record.Updating {
		if person && len(saved.Changes) > 0 {
			return learnFrom(ctx, tx, scope.UserID, saved)
		}
		return nil
	}
	rules, err := enabledRules(ctx, saved.Entity.Type)
	if err != nil || len(rules) == 0 {
		return err
	}
	wanted := &command{Type: saved.Entity.Type, RecordID: saved.Record.ID, Trigger: onCreation, Overwrite: !person && !saved.Entity.Has(aifields.FillBlankOnly), Files: []string{}}
	if person {
		wanted.RequestedBy = &scope.UserID
	}
	_, err = jobs.Enqueue(ctx, tx, wanted.job())
	return err
}

func learnFrom(ctx context.Context, tx *database.Tx, user string, saved *record.Write) error {
	keys := make([]string, len(saved.Changes))
	for index := range saved.Changes {
		keys[index] = saved.Changes[index].Field
	}
	waiting, err := openDecisions(ctx, tx, saved.Record, keys)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for index := range waiting {
		made := &waiting[index]
		if seen[made.Field] {
			continue
		}
		seen[made.Field] = true
		if err := made.learn(ctx, tx, user, saved.Changed(made.Field).New, saved.Entity.Has(aifields.TrustedCorrections)); err != nil {
			return err
		}
	}
	return nil
}

func comparable(value any) string {
	switch value := value.(type) {
	case nil:
		return ""
	case string:
		return strings.ToLower(strings.TrimSpace(value))
	}
	written, err := payload.Encode(value)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.Trim(string(written), `"`))
}

func (d *decision) learn(ctx context.Context, tx *database.Tx, user string, value any, trusted bool) error {
	now := clock.Now()
	if d.Value != nil && comparable(d.Value) == comparable(value) {
		if d.Status != proposed {
			return nil
		}
		_, err := resolve(ctx, tx, d.ID, proposed, accepted, user, now)
		return err
	}
	resolved, err := resolve(ctx, tx, d.ID, d.Status, corrected, user, now)
	if err != nil || !resolved || d.Value == nil {
		return err
	}
	texts, err := textsRead(ctx, tx, []string{d.Run})
	if err != nil {
		return err
	}
	at := clock.ExactAt(now)
	example := &Example{
		ID: clock.NewID(), Type: d.Type, Field: d.Field, Decision: &d.ID, Input: texts[d.Run], Given: d.Value, GivenLabel: d.ValueLabel,
		Correct: value, Status: Pending, Version: 1, CreatedBy: &user, CreatedAt: at, UpdatedAt: at,
	}
	if value != nil {
		if known, err := targetOf(ctx, d.Type, d.Field); err == nil && known != nil {
			example.CorrectLabel = known.labelFor(ctx, value)
		}
		if trusted {
			example.Status, example.ReviewedBy, example.ReviewedAt = Approved, &user, &at
		}
	}
	return createExample(ctx, tx, example)
}
