package connectors

import (
	"net/http"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/connectors"
	"aphel/httpapi"
	"aphel/payload"
)

type nameBody struct {
	_    payload.Strict
	Name string `json:"name"`
}

type folderBody struct {
	_          payload.Strict
	ID         *string          `json:"id"`
	Name       string           `json:"name"`
	Path       string           `json:"path"`
	Intake     string           `json:"intake"`
	Subfolders bool             `json:"include_subfolders,default"`
	Filing     *destinationBody `json:"filing"`
	Enabled    *bool            `json:"enabled"`
}

type destinationBody struct {
	_ payload.Strict
	filing
}

type foldersBody struct {
	_       payload.Strict
	Folders []folderBody `json:"folders"`
}

type shownFolder struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Path       string  `json:"path"`
	Intake     string  `json:"intake"`
	Subfolders bool    `json:"include_subfolders"`
	Filing     *filing `json:"filing"`
	Enabled    bool    `json:"enabled"`
}

type shownConnector struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Prefix    string        `json:"token_prefix"`
	Online    bool          `json:"online"`
	Sources   []string      `json:"sources"`
	Version   *string       `json:"agent_version"`
	Host      *string       `json:"agent_host"`
	SeenAt    *clock.Exact  `json:"last_seen_at"`
	Folders   []shownFolder `json:"folders"`
	CreatedAt clock.Exact   `json:"created_at"`
}

type issued struct {
	Connector *shownConnector `json:"connector"`
	Token     string          `json:"token"`
}

type move struct {
	Root string `json:"root"`
	Path string `json:"path"`
}

type shownFile struct {
	ID            string      `json:"id"`
	FolderID      *string     `json:"folder_id"`
	Path          string      `json:"relative_path"`
	Checksum      string      `json:"checksum"`
	Size          int64       `json:"size"`
	FileID        *string     `json:"file_id"`
	Status        string      `json:"status"`
	Message       *string     `json:"message"`
	RecordType    *string     `json:"record_type"`
	RecordID      *string     `json:"record_id"`
	FilingStatus  *string     `json:"filing_status"`
	FilingPath    *string     `json:"filing_path"`
	FilingMessage *string     `json:"filing_message"`
	MoveTo        *move       `json:"move_to"`
	ReceivedAt    clock.Exact `json:"received_at"`
}

type shownIntake struct {
	Key        string   `json:"key"`
	Label      string   `json:"label"`
	Extensions []string `json:"extensions"`
	Source     *string  `json:"source"`
}

type shownSource struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"`
	Queries []string `json:"queries"`
}

func each[T, S any](found []T, show func(*T) S) []S {
	shown := make([]S, len(found))
	for index := range found {
		shown[index] = show(&found[index])
	}
	return shown
}

func (f *folder) shown() shownFolder {
	return shownFolder{f.ID, f.Name, f.Path, f.Intake, f.Subfolders, f.filing(), f.Enabled}
}

func (c *connector) shown(folders []folder) *shownConnector {
	return &shownConnector{
		ID: c.ID, Name: c.Name, Prefix: c.Prefix, Online: c.online(), Sources: append([]string{}, c.Sources...), Version: c.Version, Host: c.Host,
		SeenAt: c.SeenAt, Folders: each(folders, (*folder).shown), CreatedAt: c.CreatedAt,
	}
}

func (r *received) shown() *shownFile {
	answer := &shownFile{
		ID: r.ID, FolderID: r.FolderID, Path: r.Path, Checksum: r.Checksum, Size: r.Size, FileID: r.FileID, Status: r.Status, Message: r.Message,
		RecordType: r.RecordType, RecordID: r.RecordID, FilingStatus: r.FilingStatus, FilingPath: r.FilingTarget, FilingMessage: r.FilingMessage, ReceivedAt: r.ReceivedAt,
	}
	if r.FilingStatus != nil && *r.FilingStatus == filingWaiting && r.FilingRoot != nil && r.FilingTarget != nil {
		answer.MoveTo = &move{*r.FilingRoot, *r.FilingTarget}
	}
	return answer
}

func queriesOf(declared connectors.SourceDeclaration) []string {
	return each(declared.Queries, func(query *connectors.QueryDeclaration) string { return query.Key })
}

func withToken(w http.ResponseWriter, status int) func(made *connector, token string, err error) error {
	return func(made *connector, token string, err error) error {
		if err != nil {
			return err
		}
		return httpapi.Answer(w, status, issued{made.shown(nil), token})
	}
}

func shownEntry(w http.ResponseWriter, found *entry, err error) error {
	if err != nil {
		return err
	}
	return httpapi.Answer(w, http.StatusOK, found.shown(found.folders))
}

func routes(r *httpapi.Group) {
	r.Get("/connectors", func(w http.ResponseWriter, r *http.Request) error {
		found, err := list(r.Context())
		return httpapi.Respond(w, http.StatusOK)(each(found, func(one *entry) *shownConnector { return one.shown(one.folders) }), err)
	})
	r.Post("/connectors", func(w http.ResponseWriter, r *http.Request) error {
		body, err := httpapi.Body[nameBody](w, r)
		if err != nil {
			return err
		}
		return withToken(w, http.StatusCreated)(create(r.Context(), body.Name))
	})
	r.Get("/connectors/intakes", listIntakes)
	r.Get("/connectors/sources", listSources)
	r.Get("/connectors/{id}", func(w http.ResponseWriter, r *http.Request) error {
		found, err := get(r.Context(), r.PathValue("id"))
		return shownEntry(w, found, err)
	})
	r.Patch("/connectors/{id}", func(w http.ResponseWriter, r *http.Request) error {
		body, err := httpapi.Body[nameBody](w, r)
		if err != nil {
			return err
		}
		found, err := rename(r.Context(), r.PathValue("id"), body.Name)
		return shownEntry(w, found, err)
	})
	r.Delete("/connectors/{id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("id")))
	})
	r.Post("/connectors/{id}/token", func(w http.ResponseWriter, r *http.Request) error {
		return withToken(w, http.StatusOK)(rotate(r.Context(), r.PathValue("id")))
	})
	r.Put("/connectors/{id}/folders", func(w http.ResponseWriter, r *http.Request) error {
		body, err := httpapi.Body[foldersBody](w, r)
		if err != nil {
			return err
		}
		saved, err := saveFolders(r.Context(), r.PathValue("id"), body.Folders)
		return httpapi.Respond(w, http.StatusOK)(each(saved, (*folder).shown), err)
	})
	r.Get("/connectors/{id}/files", func(w http.ResponseWriter, r *http.Request) error {
		found, err := receivedFiles(r.Context(), r.PathValue("id"))
		return httpapi.Respond(w, http.StatusOK)(each(found, (*received).shown), err)
	})
	agentRoutes(r)
}

func listIntakes(w http.ResponseWriter, r *http.Request) error {
	if err := access.Require(r.Context(), access.SettingsManage); err != nil {
		return err
	}
	found, err := intakes(r.Context())
	return httpapi.Respond(w, http.StatusOK)(each(found, func(one *intake) shownIntake {
		return shownIntake{one.key, one.label, append([]string{}, one.declaration.Extensions...), one.source}
	}), err)
}

func listSources(w http.ResponseWriter, r *http.Request) error {
	if err := access.Require(r.Context(), access.SettingsManage); err != nil {
		return err
	}
	found, err := sources(r.Context())
	return httpapi.Respond(w, http.StatusOK)(each(found, func(one *source) shownSource {
		return shownSource{one.key, one.label, one.declaration.Kind, queriesOf(one.declaration)}
	}), err)
}
