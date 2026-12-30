package certificates

import (
	"cmp"
	"context"
	"encoding/base64"
	"net/http"
	"slices"
	"strings"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

const (
	codeRequest  = "certificate_invalid_request"
	largestFile  = 64 << 10
	missingPage  = 200
	mostExamined = 20_000
)

type shown struct {
	ID                  string  `json:"id"`
	RecordType          string  `json:"record_type"`
	RecordID            string  `json:"record_id"`
	RecordName          *string `json:"record_name"`
	Kind                string  `json:"kind"`
	Holder              string  `json:"holder_name"`
	Document            *string `json:"holder_document"`
	Responsible         *string `json:"responsible_name"`
	ResponsibleDocument *string `json:"responsible_document"`
	ResponsibleBirth    *string `json:"responsible_birth"`
	Issuer              string  `json:"issuer"`
	Serial              string  `json:"serial"`
	Fingerprint         string  `json:"fingerprint"`
	NotBefore           string  `json:"not_before"`
	NotAfter            string  `json:"not_after"`
	Status              string  `json:"status"`
	UpdatedAt           string  `json:"updated_at"`
}

func (c *certificate) shown(name *string) *shown {
	if c == nil {
		return nil
	}
	answer := &shown{
		ID: c.ID, RecordType: c.RecordType, RecordID: c.RecordID, RecordName: name, Kind: c.Kind, Holder: c.Holder, Document: c.Document,
		Responsible: c.Responsible, ResponsibleDocument: c.ResponsibleDocument, Issuer: c.Issuer, Serial: c.Serial, Fingerprint: c.Fingerprint,
		NotBefore: clock.Offset(c.NotBefore), NotAfter: clock.Offset(c.NotAfter), Status: c.status(), UpdatedAt: clock.Offset(c.UpdatedAt.Time),
	}
	if c.ResponsibleBirth != nil {
		date := c.ResponsibleBirth.Format(time.DateOnly)
		answer.ResponsibleBirth = &date
	}
	return answer
}

type recordQuery struct {
	RecordType string `query:"record_type"`
	RecordID   string `query:"record_id"`
}

type missingQuery struct {
	RecordType string `query:"record_type"`
}

type uploadBody struct {
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
	File       string `json:"file_base64"`
	Password   string `json:"password"`
}

func requested(kind, written string) (change.Ref, error) {
	id, ok := clock.ParseID(written)
	if !ok {
		refusal := fault.Field("invalid record", "record_id", "must be a valid id")
		refusal.Code = codeRequest
		return change.Ref{}, refusal
	}
	return change.Ref{Type: strings.TrimSpace(kind), ID: id}, nil
}

func queried(r *http.Request) (change.Ref, error) {
	wanted, err := httpapi.Query[recordQuery](r)
	if err != nil {
		return change.Ref{}, err
	}
	return requested(wanted.RecordType, wanted.RecordID)
}

func routes(r *httpapi.Group) {
	r.Get("/certificates", func(w http.ResponseWriter, r *http.Request) error {
		of, err := queried(r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(view(r.Context(), of))
	})
	r.Post("/certificates", func(w http.ResponseWriter, r *http.Request) error {
		body, err := httpapi.Body[uploadBody](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(upload(r.Context(), body))
	})
	r.Delete("/certificates", func(w http.ResponseWriter, r *http.Request) error {
		of, err := queried(r)
		if err != nil {
			return err
		}
		return httpapi.Done(w, remove(r.Context(), of))
	})
	r.Get("/certificates/all", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(listAll(r.Context()))
	})
	r.Get("/certificates/missing", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[missingQuery](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(missing(r.Context(), strings.TrimSpace(wanted.RecordType)))
	})
}

func view(ctx context.Context, of change.Ref) (*shown, error) {
	if err := mayView(ctx); err != nil {
		return nil, err
	}
	if _, _, err := loadRecord(ctx, of); err != nil {
		return nil, err
	}
	row, err := findOf(ctx, of)
	return row.shown(nil), err
}

func upload(ctx context.Context, body uploadBody) (*shown, error) {
	file, err := base64.StdEncoding.DecodeString(strings.TrimSpace(body.File))
	if err != nil || len(file) == 0 || len(file) > largestFile {
		return nil, invalidFile("envie o arquivo .pfx ou .p12 do certificado (até 64 KB)")
	}
	of, err := requested(body.RecordType, body.RecordID)
	if err != nil {
		return nil, err
	}
	row, err := keep(ctx, of, file, body.Password)
	if err != nil {
		return nil, err
	}
	return row.shown(nil), nil
}

func listAll(ctx context.Context) ([]*shown, error) {
	if err := mayView(ctx); err != nil {
		return nil, err
	}
	rows, err := everyCertificate(ctx)
	if err != nil {
		return nil, err
	}
	byKind := map[string][]string{}
	for _, row := range rows {
		byKind[row.RecordType] = append(byKind[row.RecordType], row.RecordID)
	}
	names := map[change.Ref]*string{}
	for kind, ids := range byKind {
		if err := nameRecords(ctx, kind, ids, names); err != nil {
			return nil, err
		}
	}
	listed := []*shown{}
	for index := range rows {
		if name, visible := names[rows[index].record()]; visible {
			listed = append(listed, rows[index].shown(name))
		}
	}
	return listed, nil
}

func nameRecords(ctx context.Context, kind string, ids []string, names map[change.Ref]*string) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	entity := registry.Find(kind)
	if entity == nil {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	visible, err := query.Among(ctx, db, entity, ids)
	if fault.Forbids(err) {
		return nil
	}
	if err != nil {
		return err
	}
	loaded, err := records.Listed(ctx, entity, visible)
	for _, values := range loaded {
		id, _ := values["id"].(string)
		var name *string
		if written, ok := values["name"].(string); ok {
			name = &written
		}
		names[change.Ref{Type: kind, ID: id}] = name
	}
	return err
}

type without struct {
	RecordID string  `json:"record_id"`
	Name     string  `json:"name"`
	Document *string `json:"document"`
}

func missing(ctx context.Context, kind string) ([]without, error) {
	if err := mayView(ctx); err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, err
	}
	holders, err := holdersAmong(ctx, kind)
	if err != nil {
		return nil, err
	}
	known, err := profiles(ctx)
	if err != nil {
		return nil, err
	}
	title := cmp.Or(entity.Title, "name")
	found := []without{}
	for offset, total := 0, 1; offset < total && offset < mostExamined; offset += missingPage {
		page, all, err := records.Rows(ctx, kind, &query.Query{Offset: offset, Limit: missingPage})
		if err != nil {
			return nil, err
		}
		total = all
		for _, values := range page {
			id, _ := values["id"].(string)
			if id == "" || holders[id] {
				continue
			}
			name, _ := values[title].(string)
			found = append(found, without{id, name, firstDocument(entity, values, known)})
		}
	}
	slices.SortStableFunc(found, func(left, right without) int {
		return cmp.Compare(strings.ToLower(left.Name), strings.ToLower(right.Name))
	})
	return found, nil
}

func firstDocument(entity *record.Entity, values record.Values, known []profile) *string {
	for index := range known {
		if document := documentIn(entity, values, known[index].Identifier); document != nil {
			return document
		}
	}
	return nil
}
