package scoring

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/native"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

const longestPluginSource = 90

func missingRecord() error {
	return fault.New(fault.NotFound, "record_not_found", "record was not found")
}

func reachable(ctx context.Context, entity *record.Entity, permission access.Permission, written string) (*change.Ref, error) {
	if err := access.Require(ctx, permission); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missingRecord()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := records.Reachable(ctx, db, entity, permission, id, "")
	if err == nil && !found {
		err = missingRecord()
	}
	return &change.Ref{Type: entity.Type, ID: id}, err
}

func recordScores(ctx context.Context, kind, id string) ([]Score, error) {
	entity, err := native.EntityOf(ctx, strings.TrimSpace(kind))
	if err != nil {
		return nil, err
	}
	subject, err := reachable(ctx, entity, entity.Read, id)
	if err != nil {
		return nil, err
	}
	active, err := activeOf(ctx, entity.Type)
	if err != nil || len(active) == 0 {
		return []Score{}, err
	}
	stored, err := scoresOf(ctx, *subject)
	if err != nil {
		return nil, err
	}
	shown := make([]Score, len(active))
	for index := range active {
		shown[index] = active[index].shown(stored[active[index].ID])
	}
	slices.SortStableFunc(shown, primaryFirst)
	return shown, nil
}

type signalInput struct {
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
	Signal     Signal `json:"signal"`
	Source     string `json:"source"`
}

type recorded struct {
	Recorded bool `json:"recorded"`
}

func recordSignal(ctx context.Context, input signalInput) (done recorded, err error) {
	entity, err := native.EntityOf(ctx, strings.TrimSpace(input.RecordType))
	if err != nil {
		return done, err
	}
	subject, err := scored(ctx)
	if err != nil {
		return done, err
	}
	if !subject(entity.Type) {
		return done, missingRecord()
	}
	if entity.Update == "" {
		return done, fault.New(fault.Forbidden, access.CodePermissionDenied, "records of this type cannot be updated")
	}
	target, err := reachable(ctx, entity, entity.Update, input.RecordID)
	if err != nil {
		return done, err
	}
	source := strings.TrimSpace(input.Source)
	if length := utf8.RuneCountInString(source); length == 0 || length > longestPluginSource {
		return done, fault.Field("invalid scoring signal", "source", fmt.Sprintf("must have between 1 and %d characters", longestPluginSource))
	}
	err = inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		done.Recorded, err = recordSignals(ctx, tx, []change.Ref{*target}, input.Signal, "plugin:"+source, nil, clock.Now())
		if err != nil || !done.Recorded {
			return err
		}
		if err := change.Record(ctx, tx, change.Mutation{
			Record: target, Type: "scoring.signal_recorded", Payload: map[string]any{"signal": input.Signal, "source": source},
			Changes: []change.Field{{Field: "signal", New: input.Signal}},
		}); err != nil {
			return err
		}
		_, err := jobs.Enqueue(ctx, tx, jobs.Job{Kind: recalculateJob, Payload: map[string]any{"record_type": target.Type, "record_id": target.ID}})
		return err
	})
	return done, err
}

type scoresInput struct {
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
}

var scoresOperation = module.Handle(module.Operation[scoresInput, []Score]{Key: "scoring.scores"}, module.Spec{
	Description: "Scores of a record in every active scoring model of its type, primary first: { record_type, record_id } -> [{ model_id, model_key, model_name, is_primary, score, band, warm_from, hot_from, explanation, calculated_at }]",
	Effect:      module.Reads,
}, func(ctx context.Context, input scoresInput) ([]Score, error) {
	return recordScores(ctx, input.RecordType, input.RecordID)
})

var signalOperation = module.Handle(module.Operation[signalInput, recorded]{Key: "scoring.signal"}, module.Spec{
	Description: "Record a behavior signal on a record the actor can update and queue score recalculation; idempotent per record, signal and source: { record_type, record_id, signal: email_opened|email_clicked|email_replied|meeting_booked|form_submitted|call_connected, source } -> { recorded }",
	Effect:      module.Writes, Durable: true,
}, recordSignal)
