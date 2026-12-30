package site

import (
	"context"
	"net/http"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/limit"
	"aphel/module"
	"aphel/organization"
	"aphel/records"
)

const (
	mostDraftFields    = 10
	longestDraftValue  = 64 << 10
	tooManyPreviews    = "too many preview renders; wait a moment"
	previewPathProblem = "path must be a site path such as /about-us"
)

var previewRenders = limit.Limiter{Scope: "site.preview_render", Limit: 300, Window: time.Minute}

func previewRoutes(r *httpapi.Group) {
	r.Post("/site/preview", func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[previewInput](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(beginPreview(remembering(r.Context()), &input))
	})
	r.Post("/site/preview/render", func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[renderInput](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(renderPreview(remembering(r.Context()), &input))
	})
}

type previewInput struct {
	Theme  *string        `json:"theme"`
	Record *draftedRecord `json:"record"`
	Path   *string        `json:"path"`
}

type draftedRecord struct {
	RecordType string            `json:"record_type"`
	RecordID   string            `json:"record_id"`
	Fields     map[string]string `json:"fields,default"`
}

type startedPreview struct {
	URL     string `json:"url"`
	PageURL string `json:"page_url"`
	Expires int    `json:"expires_in_minutes"`
}

func invalidInput(format string, arguments ...any) error {
	return fault.Newf(fault.Validation, "", format, arguments...)
}

func beginPreview(ctx context.Context, input *previewInput) (*startedPreview, error) {
	config, err := organization.Configuration(ctx)
	if err != nil {
		return nil, err
	}
	runtime, err := activeRuntime(ctx)
	if err != nil {
		return nil, err
	}
	path, page := optional(input.Path), "/"
	if path != nil {
		if _, valid := localPath(*path); !valid {
			return nil, invalidInput(previewPathProblem)
		}
		page = *path
	}
	var drafted *previewedRecord
	theme := optional(input.Theme)
	if input.Record != nil {
		theme = nil
		if drafted, err = runtime.drafted(ctx, input.Record); err != nil {
			return nil, err
		}
	} else if err := requireManage(ctx); err != nil {
		return nil, err
	}
	if theme != nil && !runtime.installed(*theme) {
		return nil, invalidInput("the theme %s is not installed", *theme)
	}
	token, err := startPreview(ctx, theme, drafted, path)
	if err != nil {
		return nil, err
	}
	base := config.SiteBaseURL()
	return &startedPreview{previewLink(base, token), strings.TrimRight(base, "/") + page, previewMinutes}, nil
}

func (s *siteRuntime) drafted(ctx context.Context, input *draftedRecord) (*previewedRecord, error) {
	exposure := s.entityExposure(input.RecordType)
	if exposure == nil {
		return nil, invalidInput("%s has no public pages", input.RecordType)
	}
	id, valid := clock.ParseID(input.RecordID)
	if !valid {
		return nil, invalidInput("record_id must be a record id")
	}
	if len(input.Fields) > mostDraftFields {
		return nil, invalidInput("fields replaces at most %d fields", mostDraftFields)
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(input.RecordType)
	if err != nil {
		return nil, err
	}
	if (entity.Update == "" || access.Require(ctx, entity.Update) != nil) && requireManage(ctx) != nil {
		return nil, fault.New(fault.Forbidden, "", "previewing this record needs permission to change it")
	}
	loaded, err := records.Load(ctx, entity, id)
	if err != nil {
		return nil, err
	}
	if loaded == nil {
		return nil, fault.New(fault.NotFound, "", "the record does not exist")
	}
	values, err := plainObject(loaded)
	if err != nil {
		return nil, err
	}
	if err := checkDraftFields(exposure, values, input.Fields); err != nil {
		return nil, err
	}
	return &previewedRecord{input.RecordType, draft{id: id, fields: input.Fields}}, nil
}

func checkDraftFields(exposure *site.Exposure, values object, fields map[string]string) error {
	custom, _ := values[customFields].(object)
	for _, target := range sortedKeys(fields) {
		if !replaceable(exposure, target) {
			return invalidInput("%s is not a public field that a draft can replace", target)
		}
		_, own := values[fields[target]]
		_, added := custom[fields[target]]
		if !own && !added {
			return invalidInput("%s is not a field of the record", fields[target])
		}
	}
	return nil
}

func replaceable(exposure *site.Exposure, target string) bool {
	return exposure.Exposes(target) && !site.AlwaysPublic(target)
}

type renderInput struct {
	Record renderedRecord `json:"record"`
	Path   string         `json:"path"`
}

type renderedRecord struct {
	RecordType string         `json:"record_type"`
	RecordID   string         `json:"record_id"`
	Values     map[string]any `json:"values,default"`
}

type renderedPage struct {
	HTML string `json:"html"`
}

func renderPreview(ctx context.Context, input *renderInput) (*renderedPage, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := previewRenders.Check(ctx, scope.UserID, tooManyPreviews); err != nil {
		return nil, err
	}
	path, valid := localPath(input.Path)
	if !valid {
		return nil, invalidInput(previewPathProblem)
	}
	runtime, err := activeRuntime(ctx)
	if err != nil {
		return nil, err
	}
	drafted, err := runtime.drafted(ctx, &draftedRecord{RecordType: input.Record.RecordType, RecordID: input.Record.RecordID})
	if err != nil {
		return nil, err
	}
	if err := checkValues(runtime.entityExposure(drafted.kind), input.Record.Values); err != nil {
		return nil, err
	}
	drafted.values = input.Record.Values
	return runtime.preview(ctx, &preview{record: drafted}, path, "no site page answers this path")
}

func (s *siteRuntime) preview(ctx context.Context, shown *preview, path, missing string) (*renderedPage, error) {
	html, known, err := s.draft(ctx, shown, path)
	if err != nil {
		return nil, err
	}
	if !known {
		return nil, fault.New(fault.NotFound, "", missing)
	}
	return &renderedPage{html}, nil
}

func checkValues(exposure *site.Exposure, values map[string]any) error {
	if len(values) > mostDraftFields {
		return invalidInput("values replaces at most %d fields", mostDraftFields)
	}
	for _, target := range sortedKeys(values) {
		if !replaceable(exposure, target) {
			return invalidInput("%s is not a public field that a preview can replace", target)
		}
		text, isText := values[target].(string)
		if !isText && values[target] != nil {
			return invalidInput("%s must be text", target)
		}
		if len(text) > longestDraftValue {
			return invalidInput("%s has more than %d bytes", target, longestDraftValue)
		}
	}
	return nil
}

func hiddenAnswer(w http.ResponseWriter, page *renderedPage) error {
	w.Header().Set("Cache-Control", privateAnswer)
	page.HTML = strings.Replace(page.HTML, "<head>", `<head><meta name="robots" content="noindex,nofollow">`, 1)
	return httpapi.Answer(w, http.StatusOK, page)
}
