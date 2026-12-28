package imports

import (
	"context"
	"errors"
	"io"
	"net/http"

	"aphel/change"
	"aphel/contracts/dashboard"
	"aphel/contracts/imports"
	"aphel/contracts/notifications"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/mail"
	"aphel/module"
	"aphel/organization"
	"aphel/payload"
)

const (
	noticeFinished = "import_finished"
	noticeFailed   = "import_failed"
	longestText    = 256
)

type notImported struct{}

func (notImported) Exclude(s *database.Statement) {
	s.Add(" AND (e.origin_type IS NULL OR e.origin_type <> ?)", origin)
}

var _ dashboard.EventExclusion = notImported{}

var Module = module.Module{
	Key:         imports.Key,
	Name:        "Imports",
	Description: "CSV and XLSX imports with mapping, dry run, execution and retry of failed rows over the record type handlers",
	Tables:      []string{"import_jobs", "import_rows"},
	Contracts:   []module.Contract{imports.Contract},
	Migrations:  []module.Migration{{Version: 1, Description: "create imports", File: "0001_create_imports.sql"}},
	Jobs:        map[string]jobs.Handler{runKind: run},
	Routes:      routes,
	Extensions: []any{
		drafts{}, sources{}, personal, notImported{}, marked, source, headlines,
		files.Reference{Table: "import_jobs", Column: "file_id"}, files.Reference{Table: "import_jobs", Column: "error_file_id"},
		notifications.Definition{Kind: noticeFinished, Channels: notifications.Channels},
		notifications.Definition{Kind: noticeFailed, Channels: notifications.Channels},
	},
}

var source = &notifications.Source{
	Key:     imports.Key,
	Accepts: func(event string) bool { return event == eventCompleted || event == eventFailed },
	Intents: func(ctx context.Context, _ *notifications.Circumstances, event *change.Event) ([]notifications.Intent, error) {
		sent := map[string]any{}
		if err := payload.Decode(event.Payload, &sent); err != nil {
			return nil, err
		}
		kind, link := noticeFailed, ""
		if event.Type == eventCompleted {
			kind = noticeFinished
		}
		if id, known := sent["import_job_id"].(string); known {
			link = "/imports/" + id
		}
		return notifications.JobIntents(ctx, event, kind, link, map[string]any{"import_job_id": sent["import_job_id"], "record_type": sent["record_type"], "totals": sent["totals"]})
	},
}

var headlines = &notifications.Texts{
	Headline: func(view *notifications.View, _ string, locale mail.Locale) (string, bool) {
		switch view.Kind {
		case noticeFinished:
			return locale.Pick("Sua importação foi concluída", "Your import finished"), true
		case noticeFailed:
			return locale.Pick("Sua importação falhou", "Your import failed"), true
		}
		return "", false
	},
}

func readUpload(r *http.Request) (*imports.Draft, error) {
	config, err := organization.Configuration(r.Context())
	if err != nil {
		return nil, err
	}
	parts, err := files.FormParts(r)
	if err != nil {
		return nil, err
	}
	sent := &imports.Draft{}
	given := map[string]bool{}
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, files.InvalidPart(err)
		}
		name := part.FormName()
		if given[name] {
			name = ""
		}
		given[name] = true
		var written *string
		switch name {
		case "file":
			if sent.FileName = part.FileName(); sent.FileName == "" {
				sent.FileName = "import.csv"
			}
			sent.Content, err = files.PartBytes(part, config.MaxUpload())
		case "record_type":
			if written, err = files.PartText(part, longestText); err == nil {
				sent.RecordType = *written
			}
		case "retry_of":
			sent.RetryOf, err = files.PartText(part, longestText)
		default:
			err = fault.New(fault.Validation, "", "unexpected or repeated form field")
		}
		if err != nil {
			return nil, err
		}
	}
	var problems fault.Problems
	if !given["file"] {
		problems.Check("file", "is required")
	}
	if sent.RecordType == "" {
		problems.Check("record_type", "is required")
	}
	return sent, problems.Failure("invalid import form")
}

type listQuery struct {
	RecordType *string `query:"record_type"`
}

type rowsQuery struct {
	Status *string `query:"status"`
}

func (q *rowsQuery) wanted() (rowStatus, error) {
	switch wanted := rowStatus(httpapi.Trimmed(q.Status)); wanted {
	case "", rowPending, rowImported, rowSkipped, rowFailed:
		return wanted, nil
	}
	return "", fault.Field("invalid query", "status", "must be pending, imported, skipped or failed")
}

func routes(r *httpapi.Group) {
	r.Post("/imports", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := readUpload(r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), sent))
	})
	r.Get("/imports", func(w http.ResponseWriter, r *http.Request) error {
		asked, err := httpapi.Query[listQuery](r)
		if err != nil {
			return err
		}
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, total, err := listJobs(r.Context(), httpapi.Trimmed(asked.RecordType), page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Get("/imports/{import_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(get(r.Context(), r.PathValue("import_id")))
	})
	r.Delete("/imports/{import_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("import_id")))
	})
	r.Put("/imports/{import_id}/mapping", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := httpapi.Body[configuration](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(configure(r.Context(), r.PathValue("import_id"), sent.Mapping, sent.options()))
	})
	r.Post("/imports/{import_id}/validate", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(validate(r.Context(), r.PathValue("import_id")))
	})
	r.Post("/imports/{import_id}/start", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusAccepted)(start(r.Context(), r.PathValue("import_id")))
	})
	r.Post("/imports/{import_id}/retry-failed", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusAccepted)(retry(r.Context(), r.PathValue("import_id")))
	})
	r.Get("/imports/{import_id}/rows", listImportRows)
}

func listImportRows(w http.ResponseWriter, r *http.Request) error {
	asked, err := httpapi.Query[rowsQuery](r)
	if err != nil {
		return err
	}
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	wanted, err := asked.wanted()
	if err != nil {
		return err
	}
	found, err := visible(r.Context(), r.PathValue("import_id"))
	if err != nil {
		return err
	}
	rows, total, err := listRows(r.Context(), found.ID, wanted, page)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, rows)
}
