package files

import (
	"context"
	"time"

	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/organization"
	"aphel/tenant"
)

const (
	Type          = "file"
	eventUploaded = "file.uploaded"
)

type Upload struct {
	Name     string
	Content  []byte
	AttachTo *change.Ref
	DataXML  bool
}

type Uploaded struct {
	File       File        `json:"file"`
	Attachment *Attachment `json:"attachment"`
}

func tooLarge(limit int64) error {
	return fault.Newf(fault.TooLarge, CodeTooLarge, "the file exceeds the limit of %d bytes", limit)
}

func Save(ctx context.Context, upload Upload) (*Uploaded, error) {
	file, err := Keep(ctx, upload)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	var attached string
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) (err error) {
		attached, err = Record(ctx, tx, file, upload.AttachTo)
		return err
	})
	if err != nil {
		discard(ctx, file.StorageKey)
		return nil, err
	}
	if attached != "" {
		found, err := requireAttachment(ctx, attached)
		if err != nil {
			return nil, err
		}
		return &Uploaded{found.File, found}, nil
	}
	stored, err := Find(ctx, file.ID)
	if err != nil {
		return nil, err
	}
	if stored == nil {
		return nil, notFound()
	}
	return &Uploaded{File: *stored}, nil
}

func Keep(ctx context.Context, upload Upload) (*File, error) {
	if upload.AttachTo != nil {
		if err := requireAccess(ctx, *upload.AttachTo, canUpdate); err != nil {
			return nil, err
		}
	}
	config, err := organization.Configuration(ctx)
	if err != nil {
		return nil, err
	}
	size := int64(len(upload.Content))
	if size == 0 {
		return nil, fault.New(fault.Validation, CodeEmpty, "the file is empty")
	}
	if size > config.MaxUpload() {
		return nil, tooLarge(config.MaxUpload())
	}
	name := tidyName(upload.Name)
	kind := typeXML
	if !upload.DataXML || !dataXML(upload.Content, name) {
		kind = detect(upload.Content, name)
	}
	if kind == refused {
		return nil, fault.New(fault.Validation, CodeTypeNotAllowed, "this file type is not allowed")
	}
	return Put(ctx, name, kind, upload.Content)
}

func StorageKey(id string, moment time.Time) string { return moment.Format("2006/01/") + id }

func Record(ctx context.Context, tx *database.Tx, file *File, attachTo *change.Ref) (attachment string, err error) {
	if err = Register(ctx, tx, file); err != nil {
		return "", err
	}
	err = change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: Type, ID: file.ID},
		Type:   eventUploaded,
		Payload: struct {
			FileID   string `json:"file_id"`
			Name     string `json:"file_name"`
			Type     string `json:"mime_type"`
			Size     int64  `json:"size"`
			Checksum string `json:"checksum"`
		}{file.ID, file.Name, file.Type, file.Size, file.Checksum},
		Changes: []change.Field{{Field: "file", New: file.summary()}},
	})
	if err != nil || attachTo == nil {
		return "", err
	}
	return attach(ctx, tx, file, *attachTo)
}

func (u *User) key() *string {
	if u == nil {
		return nil
	}
	return &u.ID
}

type summary struct {
	ID   string `json:"file_id"`
	Name string `json:"file_name"`
}

func (f *File) summary() summary { return summary{f.ID, f.Name} }
