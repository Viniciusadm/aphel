package duplicates

import (
	"context"
	"net/http"
	"time"

	"aphel/change"
	"aphel/contracts/merges"
	"aphel/contracts/privacy"
	"aphel/contracts/timeline"
	"aphel/database"
	"aphel/field"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/record"
	"aphel/redaction"
	"aphel/tenant"
)

var Module = module.Module{
	Key:         "duplicates",
	Name:        "Duplicates",
	Description: "Duplicate detection rules, the duplicate queue and record merging",
	After:       []string{"leads", "trash"},
	Tables:      []string{"duplicate_candidates", "duplicate_rules", "duplicate_scan_status", "record_merges"},
	Routes:      routes,
	Jobs:        map[string]jobs.Handler{scanKind: scan, cleanupKind: cleanup},
	Schedules: []jobs.Schedule{
		{Kind: scanKind, Cron: "0 15 3 * * *", MaxAttempts: 2},
		{Kind: cleanupKind, Cron: "0 45 2 * * *", MaxAttempts: 2},
	},
	Extensions: append(operations, detector{}, mergedRecords{}, timeline.EventScope(mergedEvents), purged, personal),
	Migrations: []module.Migration{
		{Version: 1, Description: "create duplicates", File: "0001_create_duplicates.sql"},
		{Version: 2, Description: "create duplicate scan status", File: "0002_create_duplicate_scan_status.sql"},
	},
}

var purged = &record.Hooks{
	Priority: module.UsualPriority,
	Purged: func(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
		return forget(ctx, tx, subject)
	},
}

var personal = &privacy.Source{
	Key: "duplicates", Labels: field.Localized("Duplicate matches", "Correspondências de duplicados"),
	Available: func(ctx context.Context) (bool, error) {
		db, err := tenant.DB(ctx)
		if err != nil {
			return false, err
		}
		return redaction.TableExists(ctx, db, "duplicate_candidates")
	},
	Erase: func(ctx context.Context, tx *database.Tx, request *privacy.Request) (erased privacy.Erased, err error) {
		for _, subject := range request.Records {
			count, err := forgetCandidates(ctx, tx, subject)
			if err != nil {
				return erased, err
			}
			erased.Affected += int(count)
		}
		return erased, nil
	},
}

const (
	checkText = "Visible records the enabled rules consider possible duplicates of the given values (at most 10); nothing is stored: { record_type, exclude_id?, name?, first_name?, last_name?, email?, phone?, mobile?, company_id?, domain?, website?, values?: { field_key: text } } -> [{ record_id, title, rules }]"
	mergeText = "Merge duplicate_id into primary_id (the duplicate goes to the trash): { record_type, primary_id, duplicate_id, fields?: { field_key: primary|duplicate }, expected_updated_at? (primary's updated_at, ISO-8601) } -> { record_type, survivor_id, merged_id, moved }"
)

type mergeInput struct {
	RecordType string            `json:"record_type"`
	Primary    string            `json:"primary_id"`
	Duplicate  string            `json:"duplicate_id"`
	Fields     map[string]string `json:"fields,default"`
	Expected   *time.Time        `json:"expected_updated_at,default"`
}

type candidateID struct {
	ID string `json:"id"`
}

var operations = []any{
	module.Handle(module.Operation[probe, []merges.Duplicate]{Key: "duplicates.check"}, module.Spec{Effect: module.Reads, Description: checkText}, check),
	module.Handle(module.Operation[mergeInput, *mergeOutcome]{Key: "duplicates.merge"}, module.Spec{Effect: module.Writes, Durable: true, Description: mergeText},
		func(ctx context.Context, sent mergeInput) (*mergeOutcome, error) {
			return merge(ctx, &mergeRequest{sent.RecordType, sent.Primary, sent.Duplicate, sent.Fields}, sent.Expected)
		}),
	module.Handle(module.Operation[candidateID, *candidate]{Key: "duplicates.dismiss"}, module.Spec{
		Effect: module.Writes, Durable: true, Description: "Mark a duplicate candidate as not a duplicate: { id } -> candidate",
	}, func(ctx context.Context, sent candidateID) (*candidate, error) { return dismiss(ctx, sent.ID) }),
}

type kindQuery struct {
	RecordType string `query:"record_type"`
}

func routes(r *httpapi.Group) {
	r.Get("/duplicates", func(w http.ResponseWriter, r *http.Request) error {
		asked, err := httpapi.Query[listQuery](r)
		if err != nil {
			return err
		}
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, total, err := list(r.Context(), &asked, page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Get("/duplicates/types", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(types(r.Context()))
	})
	r.Get("/duplicates/rules", func(w http.ResponseWriter, r *http.Request) error {
		asked, err := httpapi.Query[kindQuery](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(rules(r.Context(), asked.RecordType))
	})
	r.Put("/duplicates/rules", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := httpapi.Body[rulesRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(saveRules(r.Context(), sent))
	})
	r.Post("/duplicates/check", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := httpapi.Body[probe](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(check(r.Context(), sent))
	})
	r.Post("/duplicates/scan", func(w http.ResponseWriter, r *http.Request) error {
		if err := requestScan(r.Context()); err != nil {
			return err
		}
		w.WriteHeader(http.StatusAccepted)
		return nil
	})
	r.Get("/duplicates/scan", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(readStatus(r.Context()))
	})
	r.Post("/duplicates/merge", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		sent, err := httpapi.Body[mergeRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(merge(r.Context(), &sent, expected))
	})
	r.Get("/duplicates/{candidate_id}", func(w http.ResponseWriter, r *http.Request) error {
		_, found, err := get(r.Context(), r.PathValue("candidate_id"))
		return httpapi.Respond(w, http.StatusOK)(found, err)
	})
	r.Post("/duplicates/{candidate_id}/dismiss", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(dismiss(r.Context(), r.PathValue("candidate_id")))
	})
}
