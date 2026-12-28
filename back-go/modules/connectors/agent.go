package connectors

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/auth"
	"aphel/clock"
	"aphel/contracts/connectors"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/tenant"
	"aphel/text"
)

const (
	codeInvalidToken = "connector_invalid_token"
	codeNoFolder     = "connector_folder_not_found"
	codeNoFile       = "connector_file_not_found"

	statusError   = "error"
	filingWaiting = "waiting"
	filingMoved   = "moved"
	filingFailed  = "failed"
	filingSkipped = "skipped"

	longestVersion = 40
	longestHost    = 255
	longestError   = 1000
	longestTarget  = 1000

	keptFiles    = 180 * 24 * time.Hour
	keptRequests = 7 * 24 * time.Hour
)

func authenticate(ctx context.Context, token string) (context.Context, *connector, error) {
	refused := fault.New(fault.Unauthorized, codeInvalidToken, "invalid connector token")
	if !strings.HasPrefix(token, tokenPrefix) {
		return ctx, nil, refused
	}
	found, err := connectorOf(ctx, auth.TokenDigest(token))
	if err != nil {
		return ctx, nil, err
	}
	if found == nil {
		return ctx, nil, refused
	}
	return access.With(ctx, access.System().ActingAs(connectors.ActorKind, found.ID)), found, recordSeen(ctx, found.ID)
}

func (c *connector) heartbeat(ctx context.Context, version, host *string, configured []string) error {
	declared, err := sources(ctx)
	if err != nil {
		return err
	}
	configured = slices.DeleteFunc(slices.Clone(configured), func(key string) bool {
		return !slices.ContainsFunc(declared, func(one source) bool { return one.key == key })
	})
	return recordHeartbeat(ctx, c.ID, shortened(version, longestVersion), shortened(host, longestHost), append([]string{}, configured...))
}

func shortened(written *string, most int) *string {
	if written == nil {
		return nil
	}
	cut := text.Cut(*written, most)
	return &cut
}

type incoming struct {
	folderID string
	path     string
	name     string
	content  []byte
}

func (c *connector) receive(ctx context.Context, sent incoming) (*received, error) {
	folders, err := foldersOf(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	folderID, _ := clock.ParseID(sent.folderID)
	at := slices.IndexFunc(folders, func(one folder) bool { return one.ID == folderID && one.Enabled })
	if at < 0 {
		return nil, fault.New(fault.NotFound, codeNoFolder, "this folder is not watched by the connector; reload its configuration")
	}
	watched, sum := &folders[at], sha256.Sum256(sent.content)
	checksum := hex.EncodeToString(sum[:])
	existing, err := receivedWith(ctx, c.ID, checksum)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return existing, existing.fileAgain(ctx, watched)
	}
	file, err := c.keep(ctx, sent)
	if err != nil {
		return nil, err
	}
	row := &received{
		ID: clock.NewID(), ConnectorID: c.ID, FolderID: &watched.ID, Path: text.Cut(strings.TrimSpace(sent.path), longestTarget),
		Checksum: checksum, Size: int64(len(sent.content)), FileID: &file.ID,
	}
	row.deliver(ctx, watched, *c.CreatedBy, sent.name)
	return row, insertReceived(ctx, row)
}

func (r *received) fileAgain(ctx context.Context, watched *folder) error {
	if r.FilingTarget == nil || r.FilingStatus != nil && *r.FilingStatus == filingSkipped || watched.Root == nil {
		return nil
	}
	waiting := filingWaiting
	r.FilingStatus, r.FilingMessage = &waiting, nil
	return updateFiling(ctx, r)
}

func (c *connector) keep(ctx context.Context, sent incoming) (*files.File, error) {
	if c.CreatedBy == nil {
		return nil, fault.New(fault.Conflict, codeWithoutOwner, "the person who created this connector no longer exists; create the connector again")
	}
	file, err := files.Put(ctx, sent.name, files.KindOf(sent.content, sent.name), sent.content)
	if err != nil {
		return nil, err
	}
	file.UploadedBy = &files.User{ID: *c.CreatedBy}
	db, err := tenant.DB(ctx)
	if err == nil {
		err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return files.Register(ctx, tx, file) })
	}
	if err != nil {
		files.Discard(ctx, file)
		return nil, err
	}
	return file, nil
}

func (r *received) deliver(ctx context.Context, watched *folder, owner, name string) {
	outcome, err := handOver(ctx, watched.Intake, owner, &connectors.IntakeFile{
		ConnectorID: r.ConnectorID, FolderID: watched.ID, FileID: *r.FileID, Name: name, RelativePath: r.Path, Checksum: r.Checksum, Size: r.Size,
	})
	now := clock.Now()
	r.ReceivedAt = clock.ExactAt(now)
	if err != nil {
		reason := fault.From(err).Error()
		r.Status, r.Message = statusError, shortened(&reason, longestError)
		return
	}
	r.Status, r.Message, r.RecordType, r.RecordID = string(outcome.Status), shortened(outcome.Message, longestError), outcome.RecordType, outcome.RecordID
	target, err := watched.destination(ctx, name, outcome, now).resolve()
	status := filingWaiting
	switch {
	case err != nil:
		status, target = filingSkipped, err.Error()
		r.FilingStatus, r.FilingMessage = &status, shortened(&target, longestError)
	case target != "":
		r.FilingStatus, r.FilingTarget, r.FilingRoot = &status, shortened(&target, longestTarget), watched.Root
	}
}

func handOver(ctx context.Context, key, owner string, file *connectors.IntakeFile) (*connectors.Outcome, error) {
	known, err := intakes(ctx)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(known, func(one intake) bool { return one.key == key })
	if at < 0 {
		return nil, fault.New(fault.NotFound, codeNoIntake, "the destination of this folder is no longer available; enable its module or plugin")
	}
	return known[at].receive(ctx, owner, file)
}

func (c *connector) reportFiling(ctx context.Context, written string, path, problem *string) error {
	missing := fault.New(fault.NotFound, codeNoFile, "this file was not received from this connector")
	id, valid := clock.ParseID(written)
	if !valid {
		return missing
	}
	row, err := receivedFrom(ctx, c.ID, id)
	if err != nil {
		return err
	}
	if row == nil {
		return missing
	}
	status := filingMoved
	moved := optional(path)
	switch {
	case problem != nil:
		status = filingFailed
		row.FilingMessage = shortened(problem, longestError)
	case moved != nil:
		row.FilingTarget, row.FilingMessage = shortened(moved, longestTarget), nil
	default:
		return fault.Field("invalid filing report", "path", "send the path or the error")
	}
	row.FilingStatus = &status
	return updateFiling(ctx, row)
}
