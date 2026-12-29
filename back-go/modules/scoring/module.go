package scoring

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/automation"
	"aphel/contracts/configuration"
	"aphel/contracts/crm"
	"aphel/contracts/organizations"
	"aphel/contracts/people"
	"aphel/fault"
	"aphel/fields"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
	"aphel/record"
)

const (
	subjectTrait = "scoring.subject"
	scoreField   = "score"
)

var Module = module.Module{
	Key:         "scoring",
	Name:        "Scoring",
	Description: "Lead scoring models (profile and behavior criteria, decay, bands) and the scores of a record with their explanation",
	Requires:    []string{people.Key, organizations.Key},
	Tables:      []string{"scoring_models", "scoring_criteria", "scoring_signals", "record_scores"},
	Extends:     []record.Addition{{Trait: subjectTrait, Derive: scoreFields}},
	Routes:      routes,
	Jobs:        map[string]jobs.Handler{recalculateJob: recalculateAsked, decayJob: decay},
	Schedules:   []jobs.Schedule{{Kind: decayJob, Cron: "0 30 3 * * *", MaxAttempts: 1}},
	Consumers:   []outbox.Consumer{{Name: "scoring.events", When: follows, Consume: observe}},
	Permissions: []access.Definition{{Permission: crm.ManageScoring, Roles: []string{"admin"}}},
	Extensions:  []any{configuration.Section(section), bandTrigger, scoresOperation, signalOperation},
	Public: []change.PublicEvent{
		{Type: bandEvent, Resource: people.Resource, Previous: &change.Previous{Changes: true},
			Description: "The score of the contact crossed into another band (cold, warm, hot) of a scoring model"},
		{Type: companyEvent, Resource: organizations.Resource, Previous: &change.Previous{Changes: true},
			Description: "The score of the company crossed into another band (cold, warm, hot) of a scoring model"},
	},
	Migrations: []module.Migration{{Version: 1, Description: "create scoring", File: "0001_create_scoring.sql"}},
}

type listQuery struct {
	RecordType *string `query:"record_type"`
}

func routes(r *httpapi.Group) {
	r.Get("/scoring/models", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[listQuery](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(listModels(r.Context(), httpapi.Trimmed(wanted.RecordType)))
	})
	r.Post("/scoring/models", httpapi.Taking(http.StatusCreated, createModel))
	r.Get("/scoring/models/{model_id}", httpapi.Finding("model_id", getModel))
	r.Patch("/scoring/models/{model_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[updateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updateModelBy(r.Context(), r.PathValue("model_id"), expected, request))
	})
	r.Delete("/scoring/models/{model_id}", httpapi.Removing("model_id", deleteModel))
	r.Post("/scoring/models/{model_id}/recalculate", func(w http.ResponseWriter, r *http.Request) error {
		if err := recalculateNow(r.Context(), r.PathValue("model_id")); err != nil {
			return err
		}
		w.WriteHeader(http.StatusAccepted)
		return nil
	})
	r.Get("/scoring/records/{record_type}/{record_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(recordScores(r.Context(), r.PathValue("record_type"), r.PathValue("record_id")))
	})
}

var (
	bands          = []string{string(cold), string(warm), string(hot)}
	directions     = []string{"up", "down"}
	triggerOptions = []string{"model_key", "band", "direction"}
)

var bandTrigger = &automation.Trigger{
	Key: bandEvent, Label: "Faixa de pontuação alterada",
	Description: "The score of the record crossed into another band of a scoring model; `model_key`, `band` (cold, warm, hot) and `direction` (up, down) narrow it",
	Options: map[string]any{
		"type": "object", "additionalProperties": false,
		"properties": map[string]any{
			"model_key": map[string]any{"type": "string"},
			"band":      map[string]any{"type": "string", "enum": bands},
			"direction": map[string]any{"type": "string", "enum": directions},
		},
	},
	Supports: func(entity *record.Entity) bool { return entity.Has(subjectTrait) },
	Listens:  func(event string) bool { return event == bandEvent || event == companyEvent },
	Candidates: func(ctx context.Context, event *change.Event) ([]automation.Candidate, error) {
		supported, err := scored(ctx)
		if err != nil || event.Record == nil || !supported(event.Record.Type) {
			return nil, err
		}
		return automation.Single(bandEvent, event, *event.Record), nil
	},
	Accepts: func(spec *automation.TriggerSpec, candidate *automation.Candidate) bool {
		var payload map[string]any
		_ = json.Unmarshal(candidate.Moment.Payload, &payload)
		return !slices.ContainsFunc(triggerOptions, func(option string) bool {
			wanted := spec.Text(option)
			return wanted != "" && wanted != text(payload, option)
		})
	},
	Check: func(spec *automation.TriggerSpec, _ *fields.Set) (problems fault.Problems) {
		if band := spec.Text("band"); band != "" && !slices.Contains(bands, band) {
			problems.Check("trigger.band", "must be cold, warm or hot")
		}
		if direction := spec.Text("direction"); direction != "" && !slices.Contains(directions, direction) {
			problems.Check("trigger.direction", "must be up or down")
		}
		return problems
	},
}

func subject(entity *record.Entity) bool { return entity.Has(subjectTrait) || entity.Custom != nil }
