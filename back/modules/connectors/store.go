package connectors

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

const (
	connectorsTable = "connectors"
	foldersTable    = "connector_folders"
	filesTable      = "connector_files"
	requestsTable   = "connector_requests"
)

type connector struct {
	ID        string       `db:"id,key"`
	Name      string       `db:"name"`
	Prefix    string       `db:"token_prefix"`
	Sources   []string     `db:"sources"`
	Version   *string      `db:"agent_version"`
	Host      *string      `db:"agent_host"`
	SeenAt    *clock.Exact `db:"last_seen_at"`
	CreatedBy *string      `db:"created_by,fixed"`
	CreatedAt clock.Exact  `db:"created_at,fixed"`
}

type folder struct {
	ID          string  `db:"id,key"`
	ConnectorID string  `db:"connector_id"`
	Name        string  `db:"name"`
	Path        string  `db:"path"`
	Intake      string  `db:"intake"`
	Subfolders  bool    `db:"include_subfolders"`
	Root        *string `db:"filing_root"`
	Accepted    *string `db:"filing_accepted"`
	Unaccepted  *string `db:"filing_unaccepted"`
	Enabled     bool    `db:"enabled"`
	Position    int     `db:"position"`
}

type received struct {
	ID            string      `db:"id,key"`
	ConnectorID   string      `db:"connector_id"`
	FolderID      *string     `db:"folder_id"`
	Path          string      `db:"relative_path"`
	Checksum      string      `db:"checksum"`
	Size          int64       `db:"size"`
	FileID        *string     `db:"file_id"`
	Status        string      `db:"status"`
	Message       *string     `db:"message"`
	RecordType    *string     `db:"record_type"`
	RecordID      *string     `db:"record_id"`
	FilingStatus  *string     `db:"filing_status"`
	FilingTarget  *string     `db:"filing_target"`
	FilingRoot    *string     `db:"filing_root"`
	FilingMessage *string     `db:"filing_message"`
	ReceivedAt    clock.Exact `db:"received_at"`
}

type request struct {
	ID          string         `db:"id,key"`
	ConnectorID *string        `db:"connector_id"`
	Source      string         `db:"source"`
	Query       string         `db:"query"`
	Params      map[string]any `db:"params"`
	Status      string         `db:"status"`
	RequestedAt time.Time      `db:"requested_at"`
}

type answer struct {
	status string
	result []byte
	reason *string
}

var (
	connectorRows = table.New[connector](connectorsTable)
	folderRows    = table.New[folder](foldersTable)
	receivedRows  = table.New[received](filesTable)
	requestRows   = table.New[request](requestsTable)
)

func everyConnector(ctx context.Context) ([]connector, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return connectorRows.Select(ctx, db, "ORDER BY name")
}

func findConnector(ctx context.Context, id string) (*connector, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return connectorRows.Find(ctx, db, id)
}

func connectorOf(ctx context.Context, digest string) (*connector, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return connectorRows.First(ctx, db, "WHERE token_hash = ?", digest)
}

func nameTaken(ctx context.Context, name, except string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := database.First(ctx, db, database.Value[string], "SELECT id FROM connectors WHERE name = ? AND id <> ? LIMIT 1", name, except)
	return found != nil, err
}

func insertConnector(ctx context.Context, tx *database.Tx, row *connector, digest string) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO connectors (id, name, token_prefix, token_hash, created_by) VALUES (?, ?, ?, ?, ?)",
		row.ID, row.Name, row.Prefix, digest, row.CreatedBy)
	return err
}

func renameConnector(ctx context.Context, tx *database.Tx, id, name string) error {
	_, err := database.Exec(ctx, tx, "UPDATE connectors SET name = ? WHERE id = ?", name, id)
	return err
}

func replaceToken(ctx context.Context, tx *database.Tx, id, prefix, digest string) error {
	_, err := database.Exec(ctx, tx, "UPDATE connectors SET token_prefix = ?, token_hash = ? WHERE id = ?", prefix, digest, id)
	return err
}

func recordSeen(ctx context.Context, id string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE connectors SET last_seen_at = ? WHERE id = ?", clock.Now(), id)
	return err
}

func recordHeartbeat(ctx context.Context, id string, version, host *string, sources []string) error {
	configured, err := database.JSON(sources)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE connectors SET last_seen_at = ?, agent_version = COALESCE(?, agent_version), agent_host = COALESCE(?, agent_host), sources = ? WHERE id = ?",
		clock.Now(), version, host, configured, id)
	return err
}

func everyFolder(ctx context.Context) ([]folder, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return folderRows.Select(ctx, db, "ORDER BY position, name")
}

func foldersOf(ctx context.Context, connectorID string) ([]folder, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return folderRows.Select(ctx, db, "WHERE connector_id = ? ORDER BY position, name", connectorID)
}

func replaceFolders(ctx context.Context, tx *database.Tx, connectorID string, folders []folder) error {
	kept := make([]string, len(folders))
	for index, one := range folders {
		kept[index] = one.ID
	}
	gone := database.NewStatement("DELETE FROM connector_folders WHERE connector_id = ?", connectorID)
	if len(kept) > 0 {
		gone.Add(" AND id NOT IN ").AddList(kept)
	}
	if _, err := database.Run(ctx, tx, gone); err != nil || len(folders) == 0 {
		return err
	}
	if _, err := database.Exec(ctx, tx, "UPDATE connector_folders SET path = CONCAT('#', id) WHERE connector_id = ?", connectorID); err != nil {
		return err
	}
	written := database.NewStatement("INSERT INTO connector_folders (id, connector_id, name, path, intake, include_subfolders, filing_root, filing_accepted, filing_unaccepted, enabled, position) VALUES ")
	for index, one := range folders {
		if index > 0 {
			written.Add(", ")
		}
		written.Add("("+database.Marks(11)+")", one.ID, connectorID, one.Name, one.Path, one.Intake, one.Subfolders, one.Root, one.Accepted, one.Unaccepted, one.Enabled, one.Position)
	}
	_, err := database.Run(ctx, tx, written.Add(" ON DUPLICATE KEY UPDATE name = VALUES(name), path = VALUES(path), intake = VALUES(intake), include_subfolders = VALUES(include_subfolders), "+
		"filing_root = VALUES(filing_root), filing_accepted = VALUES(filing_accepted), filing_unaccepted = VALUES(filing_unaccepted), enabled = VALUES(enabled), position = VALUES(position)"))
	return err
}

func receivedWith(ctx context.Context, connectorID, checksum string) (*received, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return receivedRows.First(ctx, db, "WHERE connector_id = ? AND checksum = ?", connectorID, checksum)
}

func receivedFrom(ctx context.Context, connectorID, id string) (*received, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return receivedRows.First(ctx, db, "WHERE connector_id = ? AND id = ?", connectorID, id)
}

func latestReceived(ctx context.Context, connectorID string) ([]received, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return receivedRows.Select(ctx, db, "WHERE connector_id = ? ORDER BY received_at DESC LIMIT ?", connectorID, mostFiles)
}

func insertReceived(ctx context.Context, row *received) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return receivedRows.Insert(ctx, db, row)
}

func updateFiling(ctx context.Context, row *received) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE connector_files SET filing_status = ?, filing_target = ?, filing_root = ?, filing_message = ? WHERE id = ?",
		row.FilingStatus, row.FilingTarget, row.FilingRoot, row.FilingMessage, row.ID)
	return err
}

func insertRequest(ctx context.Context, row *request) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return requestRows.Insert(ctx, db, row)
}

func claimRequest(ctx context.Context, tx *database.Tx, connectorID string, sources []string, now time.Time) (*request, error) {
	waiting := database.NewStatement("SELECT "+requestRows.Columns()+" FROM connector_requests WHERE status = ? AND (connector_id IS NULL OR connector_id = ?) AND requested_at >= ? AND source IN ",
		requestPending, connectorID, now.Add(-longestQuery)).AddList(sources).Add(" ORDER BY requested_at LIMIT 1 FOR UPDATE SKIP LOCKED")
	claimed, err := database.SelectFirst(ctx, tx, func(row database.Row) (found request, err error) {
		return found, row.Scan(requestRows.Targets(&found)...)
	}, waiting)
	if err != nil || claimed == nil {
		return nil, err
	}
	_, err = database.Exec(ctx, tx, "UPDATE connector_requests SET status = ?, claimed_by = ?, claimed_at = ? WHERE id = ?", requestClaimed, connectorID, now, claimed.ID)
	return claimed, err
}

func answerRequest(ctx context.Context, connectorID, id, status string, result, reason *string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	changed, err := database.Exec(ctx, db, "UPDATE connector_requests SET status = ?, result = ?, error = ?, finished_at = ? WHERE id = ? AND claimed_by = ? AND status = ?",
		status, result, reason, clock.Now(), id, connectorID, requestClaimed)
	return changed > 0, err
}

func answerOf(ctx context.Context, id string) (*answer, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found answer, err error) {
		return found, row.Scan(&found.status, &found.result, &found.reason)
	}, "SELECT status, result, error FROM connector_requests WHERE id = ?", id)
}

func clearResult(ctx context.Context, id string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE connector_requests SET result = NULL WHERE id = ?", id)
	return err
}

func expireRequest(ctx context.Context, id string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE connector_requests SET status = ?, finished_at = ? WHERE id = ? AND status IN (?, ?)",
		requestExpired, clock.Now(), id, requestPending, requestClaimed)
	return err
}

func forgetBefore(ctx context.Context, files, requests time.Time) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	if _, err := database.Exec(ctx, db, "DELETE FROM connector_files WHERE received_at < ?", files); err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "DELETE FROM connector_requests WHERE requested_at < ?", requests)
	return err
}
