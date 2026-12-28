package files

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"unicode/utf8"

	"aphel/change"
	"aphel/clock"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/organization"
)

const longestField = 256

type attachRequest struct {
	FileID     string `json:"file_id"`
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
}

type listQuery struct {
	RecordType string `query:"record_type"`
	RecordID   string `query:"record_id"`
}

func Mount(r *httpapi.Group) {
	r.Post("/files", upload)
	r.Get("/files/{file_id}", download)
	r.Open(http.MethodGet, "/public/files/{token}", publicDownload)
	r.Get("/attachments", listAttachments)
	r.Post("/attachments", func(w http.ResponseWriter, r *http.Request) error {
		body, err := httpapi.Body[attachRequest](w, r)
		if err != nil {
			return err
		}
		target, err := ParseRecord(body.RecordType, body.RecordID)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(Attach(r.Context(), body.FileID, target))
	})
	r.Delete("/attachments/{attachment_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, Detach(r.Context(), r.PathValue("attachment_id")))
	})
}

func listAttachments(w http.ResponseWriter, r *http.Request) error {
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	query, err := httpapi.Query[listQuery](r)
	if err != nil {
		return fault.New(fault.Validation, "", err.Error())
	}
	target, err := ParseRecord(query.RecordType, query.RecordID)
	if err != nil {
		return err
	}
	total, found, err := Attachments(r.Context(), target, page)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, found)
}

func download(w http.ResponseWriter, r *http.Request) error {
	file, err := Readable(r.Context(), r.PathValue("file_id"))
	if err != nil {
		return err
	}
	return file.Serve(w, r)
}

func publicDownload(w http.ResponseWriter, r *http.Request) error {
	missing := fault.New(fault.NotFound, CodeNotFound, "file not found")
	id, valid := openLink(r.PathValue("token"), clock.Now())
	if !valid {
		return missing
	}
	file, err := Find(r.Context(), id)
	if err != nil {
		return err
	}
	if file == nil {
		return missing
	}
	return file.Serve(w, r)
}

func upload(w http.ResponseWriter, r *http.Request) error {
	config, err := organization.Configuration(r.Context())
	if err != nil {
		return err
	}
	form, err := readForm(r, config.MaxUpload())
	if err != nil {
		return err
	}
	sent := Upload{Name: form.name, Content: form.content}
	if (form.recordType == nil) != (form.recordID == nil) {
		return fault.New(fault.Validation, "", "record_type and record_id must be sent together")
	}
	if form.recordType != nil {
		var target change.Ref
		if target, err = ParseRecord(*form.recordType, *form.recordID); err != nil {
			return err
		}
		sent.AttachTo = &target
	}
	return httpapi.Respond(w, http.StatusCreated)(Save(r.Context(), sent))
}

type form struct {
	sent       bool
	name       string
	content    []byte
	recordType *string
	recordID   *string
}

func readForm(r *http.Request, limit int64) (form, error) {
	var read form
	parts, err := FormParts(r)
	if err != nil {
		return read, err
	}
	for {
		part, err := parts.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return read, invalidPart(err)
		}
		switch name := part.FormName(); {
		case name == "file" && !read.sent:
			read.sent, read.name = true, part.FileName()
			read.content, err = PartBytes(part, limit)
		case name == "record_type" && read.recordType == nil:
			read.recordType, err = PartText(part, longestField)
		case name == "record_id" && read.recordID == nil:
			read.recordID, err = PartText(part, longestField)
		default:
			err = fault.New(fault.Validation, "", "unexpected or repeated form field")
		}
		if err != nil {
			return read, err
		}
	}
	if !read.sent {
		return read, fault.New(fault.Validation, "", "the form must include a file")
	}
	return read, nil
}

func FormParts(r *http.Request) (*multipart.Reader, error) {
	kind, parameters, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/form-data" || parameters["boundary"] == "" {
		return nil, fault.New(fault.Validation, "", "Invalid `boundary` for `multipart/form-data` request")
	}
	return multipart.NewReader(r.Body, parameters["boundary"]), nil
}

func PartBytes(part *multipart.Part, limit int64) ([]byte, error) {
	content, err := io.ReadAll(io.LimitReader(part, limit+1))
	if err != nil {
		return nil, invalidForm(`field "`+part.FormName()+`" received with incomplete data`, err)
	}
	if int64(len(content)) > limit {
		return nil, tooLarge(limit)
	}
	return content, nil
}

func PartText(part *multipart.Part, limit int64) (*string, error) {
	content, err := PartBytes(part, limit)
	if fault.Is(err, CodeTooLarge) {
		return nil, fault.New(fault.Validation, "", "form field is too long")
	}
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(content) {
		return nil, fault.New(fault.Validation, "", "form fields must be UTF-8 text")
	}
	text := strings.TrimSpace(string(content))
	return &text, nil
}

func invalidPart(err error) error {
	problem := "failed to read headers"
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		problem = "incomplete multipart stream"
	}
	return invalidForm(problem, err)
}

func invalidForm(problem string, err error) error {
	return &fault.Error{Kind: fault.Validation, Message: "invalid multipart form: " + problem, Cause: err}
}
