package files

import (
	"context"
	"io"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/organization"
	"aphel/tenant"
)

const (
	CodeNotFound           = "file_not_found"
	CodeAttachmentNotFound = "attachment_not_found"
	CodeTooLarge           = "file_too_large"
	CodeEmpty              = "empty_file"
	CodeTypeNotAllowed     = "file_type_not_allowed"
	CodeAlreadyAttached    = "already_attached"
	CodeUnsupportedRecord  = "unsupported_record_type"

	fileColumns = "f.id, f.storage_key, f.original_name, f.mime_type, f.size, f.checksum, f.uploaded_by, fu.display_name, f.created_at"
	fileTables  = "files f LEFT JOIN users fu ON fu.id = f.uploaded_by"
)

type User struct {
	ID   string `json:"id"`
	Name string `json:"display_name"`
}

type File struct {
	ID         string       `json:"id"`
	StorageKey string       `json:"-"`
	Name       string       `json:"original_name"`
	Type       string       `json:"mime_type"`
	Size       int64        `json:"size"`
	Checksum   string       `json:"checksum"`
	UploadedBy *User        `json:"uploaded_by"`
	CreatedAt  clock.Moment `json:"created_at"`
	URL        string       `json:"download_url"`
}

type user struct{ id, name *string }

func (u user) reference() *User {
	if u.id == nil {
		return nil
	}
	found := &User{ID: *u.id}
	if u.name != nil {
		found.Name = *u.name
	}
	return found
}

func (f *File) scan(row database.Row, before ...any) error {
	var uploader user
	err := row.Scan(append(before, &f.ID, &f.StorageKey, &f.Name, &f.Type, &f.Size, &f.Checksum, &uploader.id, &uploader.name, &f.CreatedAt)...)
	f.UploadedBy, f.URL = uploader.reference(), "/api/v1/files/"+f.ID
	return err
}

func Find(ctx context.Context, id string) (*File, error) {
	known, valid := clock.ParseID(id)
	if !valid {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found File, err error) {
		return found, found.scan(row)
	}, "SELECT "+fileColumns+" FROM "+fileTables+" WHERE f.id = ? AND f.deleted_at IS NULL", known)
}

func (f *File) Open(ctx context.Context) (io.ReadCloser, error) {
	kept, err := organization.Storage(ctx)
	if err != nil {
		return nil, err
	}
	return kept.Open(ctx, f.StorageKey)
}

func Readable(ctx context.Context, id string) (*File, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	file, err := Find(ctx, id)
	if err != nil {
		return nil, err
	}
	if file == nil {
		return nil, notFound()
	}
	mine := file.UploadedBy != nil && file.UploadedBy.ID == scope.UserID
	generated, err := generatedAs(ctx, file.ID)
	switch {
	case err != nil:
		return nil, err
	case generated == Restricted, generated == ForRequester && !mine:
		return nil, notFound()
	case generated == ForRequester, mine, scope.Has(access.SettingsManage):
		return file, nil
	}
	records, err := AttachedRecords(ctx, file.ID)
	if err != nil {
		return nil, err
	}
	for _, record := range records {
		if readable, err := canRead(ctx, record); err == nil && readable {
			return file, nil
		}
	}
	return nil, notFound()
}

func notFound() error { return fault.New(fault.NotFound, CodeNotFound, "file was not found") }
