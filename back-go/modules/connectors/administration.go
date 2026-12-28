package connectors

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/auth"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/records"
	"aphel/tenant"
)

const (
	recordType  = "connectors.connector"
	tokenPrefix = "apc_"
	shownToken  = 8

	codeNotFound  = "connector_not_found"
	codeNameTaken = "connector_name_taken"
	codeInvalid   = "connector_invalid"

	longestName = 120
	longestPath = 500
	mostFolders = 50
	mostFiles   = 100
	online      = 2 * time.Minute
)

func notFound() error { return fault.New(fault.NotFound, codeNotFound, "connector not found") }

func (c *connector) online() bool { return c.SeenAt != nil && clock.Now().Sub(c.SeenAt.Time) < online }

func issueToken() (token, prefix, digest string) {
	secret, _ := auth.IssueToken()
	token = tokenPrefix + secret
	return token, tokenPrefix + secret[:shownToken], auth.TokenDigest(token)
}

type folderSnapshot struct {
	Name       string  `json:"name"`
	Path       string  `json:"path"`
	Intake     string  `json:"intake"`
	Subfolders bool    `json:"include_subfolders"`
	Filing     *filing `json:"filing"`
	Enabled    bool    `json:"enabled"`
}

func snapshots(folders []folder) []folderSnapshot {
	taken := make([]folderSnapshot, len(folders))
	for index := range folders {
		one := &folders[index]
		taken[index] = folderSnapshot{one.Name, one.Path, one.Intake, one.Subfolders, one.filing(), one.Enabled}
	}
	return taken
}

func (c *connector) snapshot(folders []folder) any {
	return map[string]any{"name": c.Name, "folders": snapshots(folders)}
}

func (c *connector) change(ctx context.Context, event string, changed change.Field, write func(ctx context.Context, tx *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := write(ctx, tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: recordType, ID: c.ID}, Type: event,
			Payload: map[string]string{"connector_id": c.ID}, Changes: []change.Field{changed},
		})
	})
}

func freeName(ctx context.Context, written, except string) (string, error) {
	name := strings.TrimSpace(written)
	if name == "" || len([]rune(name)) > longestName {
		return "", invalid("invalid connector", fault.Violation{Field: "name", Message: fmt.Sprintf("write a name with up to %d characters", longestName)})
	}
	taken, err := nameTaken(ctx, name, except)
	if err == nil && taken {
		err = fault.New(fault.Conflict, codeNameTaken, "another connector already uses this name")
	}
	return name, err
}

func invalid(message string, violations ...fault.Violation) error {
	refusal := fault.Fields(message, violations...)
	refusal.Code = codeInvalid
	return refusal
}

type entry struct {
	*connector
	folders []folder
}

func list(ctx context.Context) ([]entry, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	found, err := everyConnector(ctx)
	if err != nil {
		return nil, err
	}
	folders, err := everyFolder(ctx)
	if err != nil {
		return nil, err
	}
	byConnector := map[string][]folder{}
	for _, one := range folders {
		byConnector[one.ConnectorID] = append(byConnector[one.ConnectorID], one)
	}
	entries := make([]entry, len(found))
	for index := range found {
		entries[index] = entry{&found[index], byConnector[found[index].ID]}
	}
	return entries, nil
}

func managed(ctx context.Context, written string) (*connector, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, notFound()
	}
	found, err := findConnector(ctx, id)
	if err == nil && found == nil {
		err = notFound()
	}
	return found, err
}

func get(ctx context.Context, id string) (*entry, error) {
	found, err := managed(ctx, id)
	if err != nil {
		return nil, err
	}
	folders, err := foldersOf(ctx, found.ID)
	return &entry{found, folders}, err
}

func create(ctx context.Context, written string) (*connector, string, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, "", err
	}
	name, err := freeName(ctx, written, "")
	if err != nil {
		return nil, "", err
	}
	token, prefix, digest := issueToken()
	made := &connector{ID: clock.NewID(), Name: name, Prefix: prefix, Sources: []string{}, CreatedBy: records.Creator(ctx), CreatedAt: clock.ExactAt(clock.Now())}
	return made, token, made.change(ctx, "connector.created", change.Field{Field: "connector", New: made.snapshot(nil)}, func(ctx context.Context, tx *database.Tx) error {
		return insertConnector(ctx, tx, made, digest)
	})
}

func rename(ctx context.Context, id, written string) (*entry, error) {
	found, err := get(ctx, id)
	if err != nil {
		return nil, err
	}
	name, err := freeName(ctx, written, found.ID)
	if err != nil {
		return nil, err
	}
	before := found.Name
	found.Name = name
	return found, found.change(ctx, "connector.updated", change.Field{Field: "name", Old: before, New: name}, func(ctx context.Context, tx *database.Tx) error {
		return renameConnector(ctx, tx, found.ID, name)
	})
}

func rotate(ctx context.Context, id string) (*connector, string, error) {
	found, err := managed(ctx, id)
	if err != nil {
		return nil, "", err
	}
	token, prefix, digest := issueToken()
	before := found.Prefix
	found.Prefix = prefix
	return found, token, found.change(ctx, "connector.token_rotated", change.Field{Field: "token_prefix", Old: before, New: prefix}, func(ctx context.Context, tx *database.Tx) error {
		return replaceToken(ctx, tx, found.ID, prefix, digest)
	})
}

func remove(ctx context.Context, id string) error {
	found, err := get(ctx, id)
	if err != nil {
		return err
	}
	return found.change(ctx, "connector.deleted", change.Field{Field: "connector", Old: found.snapshot(found.folders)}, func(ctx context.Context, tx *database.Tx) error {
		return connectorRows.Delete(ctx, tx, found.connector)
	})
}

func saveFolders(ctx context.Context, id string, inputs []folderBody) ([]folder, error) {
	found, err := get(ctx, id)
	if err != nil {
		return nil, err
	}
	known, err := intakes(ctx)
	if err != nil {
		return nil, err
	}
	folders, err := checkFolders(found, inputs, func(key string) bool {
		return slices.ContainsFunc(known, func(one intake) bool { return one.key == key })
	})
	if err != nil {
		return nil, err
	}
	changed := change.Field{Field: "folders", Old: snapshots(found.folders), New: snapshots(folders)}
	return folders, found.change(ctx, "connector.updated", changed, func(ctx context.Context, tx *database.Tx) error {
		return replaceFolders(ctx, tx, found.ID, folders)
	})
}

func receivedFiles(ctx context.Context, id string) ([]received, error) {
	found, err := managed(ctx, id)
	if err != nil {
		return nil, err
	}
	return latestReceived(ctx, found.ID)
}
