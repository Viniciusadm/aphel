package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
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
	err = db.Transaction(ctx, func(tx *database.Tx) (err error) {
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
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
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
	sum := sha256.Sum256(upload.Content)
	file := &File{ID: clock.NewID(), Name: name, Type: kind, Size: size, Checksum: hex.EncodeToString(sum[:]), CreatedAt: clock.Moment{Time: clock.Now()}}
	file.StorageKey = storageKey(file.ID, file.CreatedAt.Time)
	if !scope.IsSystem() {
		file.UploadedBy = &User{ID: scope.UserID}
	}
	kept, err := organization.Storage(ctx)
	if err != nil {
		return nil, err
	}
	return file, kept.Put(ctx, file.StorageKey, bytes.NewReader(upload.Content), size)
}

func storageKey(id string, moment time.Time) string { return moment.Format("2006/01/") + id }

func Record(ctx context.Context, tx *database.Tx, file *File, attachTo *change.Ref) (attachment string, err error) {
	_, err = database.Exec(ctx, tx, "INSERT INTO files (id, storage_key, original_name, mime_type, size, checksum, uploaded_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		file.ID, file.StorageKey, file.Name, file.Type, file.Size, file.Checksum, file.UploadedBy.key(), file.CreatedAt)
	if err != nil {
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
