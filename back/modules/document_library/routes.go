package document_library

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
	"aphel/modules/document_library/reading"
	"aphel/organization"
	"aphel/payload"
	"aphel/records"
	"aphel/tenant"
)

const (
	longestField = 16_384
	longestKind  = 262_144
)

type ownerRulesBody struct {
	_     payload.Strict
	Rules []reading.OwnerRule `json:"rules"`
}

type uploadAnswer struct {
	Outcome  string        `json:"outcome"`
	Document *document     `json:"document"`
	Pending  *shownPending `json:"pending"`
}

func routes(r *httpapi.Group) {
	r.Get("/document-library/types", httpapi.Listing(listKinds))
	r.Post("/document-library/types", httpapi.Taking(http.StatusCreated, createKind))
	r.Put("/document-library/types/{type_id}", httpapi.Changing(http.StatusOK, "type_id", updateKind))
	r.Delete("/document-library/types/{type_id}", httpapi.Removing("type_id", deleteKind))
	r.Post("/document-library/types/test", testKind)
	r.Get("/document-library/owner-rules", httpapi.Listing(listOwnerRules))
	r.Put("/document-library/owner-rules", httpapi.Taking(http.StatusOK, saveOwnerRules))
	r.Get("/document-library/inbox", httpapi.Listing(listPending))
	r.Get("/document-library/inbox/count", httpapi.Listing(pendingCount))
	r.Post("/document-library/inbox/reprocess", httpapi.Listing(reprocess))
	r.Post("/document-library/inbox/{item_id}/resolve", httpapi.Changing(http.StatusOK, "item_id", resolve))
	r.Post("/document-library/inbox/{item_id}/discard", httpapi.Removing("item_id", discard))
	r.Get("/document-library/inbox/{item_id}/text", httpapi.Finding("item_id", pendingText))
	r.Get("/document-library/inbox/{item_id}/file", func(w http.ResponseWriter, r *http.Request) error {
		return send(w)(downloadPending(r.Context(), r.PathValue("item_id")))
	})
	r.Get("/document-library/records/{record_type}/{record_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(documentsOfRecord(r.Context(), r.PathValue("record_type"), r.PathValue("record_id")))
	})
	r.Post("/document-library/documents", upload)
	r.Get("/document-library/documents/{document_id}/file", func(w http.ResponseWriter, r *http.Request) error {
		return send(w)(download(r.Context(), r.PathValue("document_id")))
	})
	r.Get("/document-library/matrix", showMatrix)
	r.Get("/document-library/downloads", showDownloads)
}

func send(w http.ResponseWriter) func(*fileContent, error) error {
	return func(file *fileContent, err error) error {
		if err != nil {
			return err
		}
		name := strings.Map(func(letter rune) rune {
			switch {
			case letter == '"' || letter == '\\':
				return -1
			case letter < ' ' || letter > '~':
				return '_'
			}
			return letter
		}, file.name)
		header := w.Header()
		header.Set("Content-Type", file.kind)
		header.Set("Content-Disposition", `inline; filename="`+name+`"`)
		header.Set("Cache-Control", "private, no-store")
		header.Set("X-Content-Type-Options", "nosniff")
		_, err = w.Write(file.content)
		return err
	}
}

func showMatrix(w http.ResponseWriter, r *http.Request) error {
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	asked, err := httpapi.Query[matrixQuery](r)
	if err != nil {
		return err
	}
	search := ""
	if asked.Search != nil && strings.TrimSpace(*asked.Search) != "" {
		search = *asked.Search
	}
	rows, total, err := matrix(r.Context(), &asked, search, page.Offset(), page.Size)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, rows)
}

func showDownloads(w http.ResponseWriter, r *http.Request) error {
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	asked, err := httpapi.Query[downloadsQuery](r)
	if err != nil {
		return err
	}
	found, total, err := searchDownloads(r.Context(), &asked, page.Offset(), page.Size)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, found)
}

type form struct {
	name    string
	content []byte
	sent    bool
	texts   map[string]*string
}

func readForm(r *http.Request, unnamed string, texts map[string]int64) (*form, error) {
	config, err := organization.Configuration(r.Context())
	if err != nil {
		return nil, err
	}
	parts, err := files.FormParts(r)
	if err != nil {
		return nil, err
	}
	read := &form{texts: map[string]*string{}}
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			return read, nil
		}
		if err != nil {
			return nil, files.InvalidPart(err)
		}
		name := part.FormName()
		limit, known := texts[name]
		switch {
		case name == "file" && !read.sent:
			read.sent, read.name = true, files.TidyName(cmp.Or(part.FileName(), unnamed))
			read.content, err = files.PartBytes(part, config.MaxUpload())
		case known && read.texts[name] == nil:
			read.texts[name], err = files.PartText(part, limit)
		default:
			err = fault.New(fault.Validation, "", "unexpected or repeated form field")
		}
		if err != nil {
			return nil, err
		}
	}
}

func (f *form) text(name string) string {
	if written := f.texts[name]; written != nil {
		return *written
	}
	return ""
}

func testKind(w http.ResponseWriter, r *http.Request) error {
	if err := access.Require(r.Context(), canManage); err != nil {
		return err
	}
	sent, err := readForm(r, "file.pdf", map[string]int64{"type": longestKind})
	if err != nil {
		return err
	}
	var candidate *reading.Written
	if written := sent.texts["type"]; written != nil {
		candidate = &reading.Written{}
		if err := payload.DecodeText([]byte(*written), candidate, "type"); err != nil {
			return err
		}
	}
	if !sent.sent {
		return fault.Field("missing file", "file", "choose a PDF")
	}
	return httpapi.Respond(w, http.StatusOK)(try(r.Context(), sent.name, sent.content, candidate))
}

func (f *form) owner(r *http.Request) (*change.Ref, error) {
	kind, id := f.text("record_type"), f.text("record_id")
	if kind == "" && id == "" {
		return nil, nil
	}
	if kind == "" || id == "" {
		return nil, fault.Field("incomplete owner", "record_id", "send record_type and record_id together")
	}
	subject, err := records.Accessible(r.Context(), kind, id, records.Updating)
	return &subject, err
}

func upload(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	if err := access.Require(ctx, canUpload); err != nil {
		return err
	}
	sent, err := readForm(r, "file", map[string]int64{"record_type": longestField, "record_id": longestField, "document_type_id": longestField, "metadata": longestField})
	if err != nil {
		return err
	}
	received := &incoming{name: sent.name, source: fromUpload}
	if written := sent.texts["metadata"]; written != nil {
		if err := payload.DecodeText([]byte(*written), &received.metadata, "metadata"); err != nil {
			return err
		}
		received.metadata = tidyMetadata(received.metadata)
	}
	if !sent.sent {
		return fault.Field("missing file", "file", "choose a file")
	}
	if len(sent.content) == 0 {
		return fault.New(fault.Validation, files.CodeEmpty, "the file is empty")
	}
	kind, err := files.Allowed(sent.content, sent.name)
	if err != nil {
		return err
	}
	if received.owner, err = sent.owner(r); err != nil {
		return err
	}
	if written := sent.text("document_type_id"); written != "" {
		if received.kindID, err = identified(written, kindMissing); err != nil {
			return err
		}
	}
	if err := received.keep(r, kind, sent.content); err != nil {
		return err
	}
	kept, err := ingest(ctx, received, sent.content)
	if err != nil {
		return err
	}
	answer := uploadAnswer{Outcome: kept.result, Document: kept.document}
	if kept.pending != nil {
		answer.Pending = &showPending(ctx, *kept.pending)[0]
	}
	return httpapi.Answer(w, http.StatusOK, answer)
}

func (i *incoming) keep(r *http.Request, kind string, content []byte) error {
	file, err := files.Put(r.Context(), i.name, kind, content)
	if err != nil {
		return err
	}
	i.fileID, i.checksum, i.size = file.ID, file.Checksum, file.Size
	db, err := tenant.DB(r.Context())
	if err != nil {
		return err
	}
	return db.Transaction(r.Context(), func(ctx context.Context, tx *database.Tx) error { return files.Register(ctx, tx, file) })
}
