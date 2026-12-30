package files

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/tenant"
)

const (
	EventAttached = "attachment.added"
	EventDetached = "attachment.removed"

	attachmentQuery = "SELECT a.id, a.record_type, a.record_id, a.created_by, cu.display_name, a.created_at, " + fileColumns + " FROM attachments a " +
		"JOIN files f ON f.id = a.file_id AND f.deleted_at IS NULL LEFT JOIN users fu ON fu.id = f.uploaded_by LEFT JOIN users cu ON cu.id = a.created_by WHERE "
)

type Attachment struct {
	ID         string       `json:"id"`
	RecordType string       `json:"record_type"`
	RecordID   string       `json:"record_id"`
	File       File         `json:"file"`
	CreatedBy  *User        `json:"created_by"`
	CreatedAt  clock.Moment `json:"created_at"`
}

func scanAttachment(row database.Row) (found Attachment, err error) {
	var author user
	err = found.File.scan(row, &found.ID, &found.RecordType, &found.RecordID, &author.id, &author.name, &found.CreatedAt)
	found.CreatedBy = author.reference()
	return found, err
}

func (a *Attachment) record() change.Ref { return change.Ref{Type: a.RecordType, ID: a.RecordID} }

func requireAttachment(ctx context.Context, id string) (*Attachment, error) {
	known, valid := clock.ParseID(id)
	if !valid {
		return nil, attachmentNotFound()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, scanAttachment, attachmentQuery+"a.id = ?", known)
	if err == nil && found == nil {
		return nil, attachmentNotFound()
	}
	return found, err
}

func attachmentNotFound() error {
	return fault.New(fault.NotFound, CodeAttachmentNotFound, "attachment was not found")
}

func Attachments(ctx context.Context, target change.Ref, page httpapi.Page) (total int, found []Attachment, err error) {
	if err := requireAccess(ctx, target, CanRead); err != nil {
		return 0, nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, nil, err
	}
	counted, err := database.First(ctx, db, database.Value[int],
		"SELECT COUNT(*) FROM attachments a JOIN files f ON f.id = a.file_id AND f.deleted_at IS NULL WHERE a.record_type = ? AND a.record_id = ?", target.Type, target.ID)
	if err != nil || *counted <= page.Offset() {
		return pointed(counted), nil, err
	}
	found, err = database.All(ctx, db, scanAttachment, attachmentQuery+"a.record_type = ? AND a.record_id = ? ORDER BY a.created_at DESC, a.id DESC LIMIT ? OFFSET ?",
		target.Type, target.ID, page.Size, page.Offset())
	return *counted, found, err
}

func pointed(count *int) int {
	if count == nil {
		return 0
	}
	return *count
}

func AttachedTo(ctx context.Context, kind string, ids []string) (map[string][]File, error) {
	byRecord := map[string][]File{}
	if len(ids) == 0 {
		return byRecord, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.All(ctx, db, scanAttachment,
		attachmentQuery+"a.record_type = ? AND a.record_id IN ("+database.Marks(len(ids))+") ORDER BY a.created_at DESC, a.id DESC", append([]any{kind}, database.Arguments(ids)...)...)
	for _, attachment := range found {
		byRecord[attachment.RecordID] = append(byRecord[attachment.RecordID], attachment.File)
	}
	return byRecord, err
}

func AttachedRecords(ctx context.Context, fileID string) ([]change.Ref, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found change.Ref, err error) {
		return found, row.Scan(&found.Type, &found.ID)
	}, "SELECT record_type, record_id FROM attachments WHERE file_id = ? ORDER BY created_at", fileID)
}

func Attach(ctx context.Context, fileID string, target change.Ref) (*Attachment, error) {
	if err := requireAccess(ctx, target, canUpdate); err != nil {
		return nil, err
	}
	file, err := Readable(ctx, fileID)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	var id string
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) (err error) {
		id, err = attach(ctx, tx, file, target)
		return err
	})
	if err != nil {
		return nil, err
	}
	return requireAttachment(ctx, id)
}

func attach(ctx context.Context, tx *database.Tx, file *File, target change.Ref) (string, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return "", err
	}
	var author *string
	if !scope.IsSystem() {
		author = &scope.UserID
	}
	id := clock.NewID()
	added, err := database.Exec(ctx, tx, "INSERT INTO attachments (id, file_id, record_type, record_id, created_by, created_at) SELECT ?, f.id, ?, ?, ?, ? FROM files f WHERE f.id = ? AND f.deleted_at IS NULL",
		id, target.Type, target.ID, author, clock.Now(), file.ID)
	if database.Duplicated(err) {
		return "", fault.New(fault.Conflict, CodeAlreadyAttached, "the file is already attached to this record")
	}
	if err != nil {
		return "", err
	}
	if added != 1 {
		return "", notFound()
	}
	return id, change.Record(ctx, tx, change.Mutation{
		Record:  &target,
		Type:    EventAttached,
		Payload: attachmentPayload(id, file),
		Changes: []change.Field{{Field: "attachment", New: file.summary()}},
	})
}

func attachmentPayload(id string, file *File) any {
	return struct {
		ID     string `json:"attachment_id"`
		FileID string `json:"file_id"`
		Name   string `json:"file_name"`
		Type   string `json:"mime_type"`
		Size   int64  `json:"size"`
	}{id, file.ID, file.Name, file.Type, file.Size}
}

func Detach(ctx context.Context, id string) error {
	found, err := requireAttachment(ctx, id)
	if err != nil {
		return err
	}
	target := found.record()
	if err := requireAccess(ctx, target, canUpdate); err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		removed, err := database.Exec(ctx, tx, "DELETE FROM attachments WHERE id = ?", found.ID)
		if err != nil {
			return err
		}
		if removed != 1 {
			return attachmentNotFound()
		}
		return change.Record(ctx, tx, change.Mutation{
			Record:  &target,
			Type:    EventDetached,
			Payload: attachmentPayload(found.ID, &found.File),
			Changes: []change.Field{{Field: "attachment", Old: found.File.summary()}},
		})
	})
}
