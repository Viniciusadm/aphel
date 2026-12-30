package sla

import (
	"net/http"

	"aphel/contracts/ai"
	"aphel/contracts/configuration"
	"aphel/contracts/notifications"
	contract "aphel/contracts/sla"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/record"
	"aphel/records"
)

var Module = module.Module{
	Key:         contract.Key,
	Name:        "SLA",
	Description: "Deadlines for any record with stages: policies by kind of record and rule, first response and resolution targets in working time, stages that pause the clock, attention and critical levels, and events when a deadline is at risk or missed",
	Requires:    []string{"workflow"},
	After:       []string{"business_calendar"},
	Tables:      []string{"sla_policies", "sla_clocks"},
	Migrations:  []module.Migration{{Version: 1, Description: "create sla policies and clocks", File: "0001_create_sla.sql"}},
	Routes:      routes,
	Jobs:        map[string]jobs.Handler{evaluateJob: evaluate},
	Schedules:   []jobs.Schedule{{Kind: evaluateJob, Cron: "0 * * * * *", MaxAttempts: 1}},
	Extensions: []any{
		contract.Milestones(milestones{}), contract.Reader(reader{}),
		&record.Hooks{Priority: module.UsualPriority, Saved: follow, Purged: forget},
		&ai.ContextSource{Key: "sla.deadlines", Applies: func(string) bool { return true }, Sections: deadlines},
		configuration.Section(section), references,
		&notifications.Source{Key: contract.Key, Accepts: announces, Intents: intents}, &notifications.Texts{Headline: headline},
		notifications.Definition{Kind: atRisk, EmailByDefault: true, PushByDefault: true},
		notifications.Definition{Kind: missed, EmailByDefault: true, PushByDefault: true},
	},
}

type clockFilter struct {
	Type string `query:"record_type"`
	ID   string `query:"record_id"`
}

func routes(r *httpapi.Group) {
	r.Get("/sla/policies", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(list(r.Context()))
	})
	r.Post("/sla/policies", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[saveRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), &request))
	})
	r.Patch("/sla/policies/{policy_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[saveRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue("policy_id"), &request, expected))
	})
	r.Delete("/sla/policies/{policy_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("policy_id")))
	})
	r.Get("/sla/clocks", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[clockFilter](r)
		if err != nil {
			return err
		}
		subject, err := records.Accessible(r.Context(), wanted.Type, wanted.ID, records.Reading)
		if err != nil {
			return err
		}
		found, err := clocksOf(r.Context(), subject)
		return httpapi.Respond(w, http.StatusOK)(append([]runningClock{}, found...), err)
	})
}
