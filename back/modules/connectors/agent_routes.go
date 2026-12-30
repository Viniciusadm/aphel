package connectors

import (
	"context"
	"io"
	"mime/multipart"
	"net/http"

	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
	"aphel/organization"
	"aphel/payload"
)

const longestField = 2048

type agentFolder struct {
	ID         string   `json:"id"`
	Path       string   `json:"path"`
	Subfolders bool     `json:"include_subfolders"`
	Extensions []string `json:"extensions"`
}

type agentQuery struct {
	Key       string   `json:"key"`
	Statement string   `json:"statement"`
	Params    []string `json:"params"`
}

type agentSource struct {
	Key     string       `json:"key"`
	Kind    string       `json:"kind"`
	Queries []agentQuery `json:"queries"`
}

type agentConfig struct {
	ConnectorID string        `json:"connector_id"`
	Name        string        `json:"name"`
	PollSeconds int           `json:"poll_seconds"`
	Folders     []agentFolder `json:"folders"`
	Sources     []agentSource `json:"sources"`
}

type heartbeatBody struct {
	_       payload.Strict
	Version *string  `json:"version"`
	Host    *string  `json:"host"`
	Sources []string `json:"sources,default"`
}

type movedBody struct {
	_     payload.Strict
	Path  *string `json:"path"`
	Error *string `json:"error"`
}

type resultBody struct {
	_     payload.Strict
	Rows  []map[string]any `json:"rows,default"`
	Error *string          `json:"error"`
}

type waitQuery struct {
	Wait *uint32 `query:"wait"`
}

type agentRequest struct {
	ID        string         `json:"id"`
	Source    string         `json:"source"`
	Query     string         `json:"query"`
	Statement string         `json:"statement"`
	Params    map[string]any `json:"params"`
}

type agentHandler func(c *connector, w http.ResponseWriter, r *http.Request) error

func byAgent(handle agentHandler) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		token, sent := httpapi.BearerToken(r)
		if !sent || token == "" {
			return fault.New(fault.Unauthorized, codeInvalidToken, "missing connector token")
		}
		ctx, found, err := authenticate(r.Context(), token)
		if err != nil {
			return err
		}
		return handle(found, w, r.WithContext(ctx))
	}
}

func told[T any](take func(c *connector, body T, r *http.Request) error) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		body, err := httpapi.Body[T](w, r)
		if err != nil {
			return err
		}
		return byAgent(func(c *connector, w http.ResponseWriter, r *http.Request) error {
			return httpapi.Done(w, take(c, body, r))
		})(w, r)
	}
}

func agentRoutes(r *httpapi.Group) {
	const root = "/connectors/agent"
	r.Open(http.MethodGet, root+"/config", byAgent(func(c *connector, w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(c.config(r.Context()))
	}))
	r.Open(http.MethodPost, root+"/heartbeat", told(func(c *connector, body heartbeatBody, r *http.Request) error {
		return c.heartbeat(r.Context(), body.Version, body.Host, body.Sources)
	}))
	r.Open(http.MethodPost, root+"/files", byAgent(sendFile))
	r.Open(http.MethodPost, root+"/files/{id}/filing", told(func(c *connector, body movedBody, r *http.Request) error {
		return c.reportFiling(r.Context(), r.PathValue("id"), body.Path, body.Error)
	}))
	r.Open(http.MethodGet, root+"/requests", nextRequest)
	r.Open(http.MethodPost, root+"/requests/{id}/result", told(func(c *connector, body resultBody, r *http.Request) error {
		return c.finish(r.Context(), r.PathValue("id"), body.Rows, body.Error)
	}))
}

func (c *connector) config(ctx context.Context) (*agentConfig, error) {
	known, err := intakes(ctx)
	if err != nil {
		return nil, err
	}
	declared, err := sources(ctx)
	if err != nil {
		return nil, err
	}
	folders, err := foldersOf(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	accepted := map[string][]string{}
	for _, one := range known {
		accepted[one.key] = append([]string{}, one.declaration.Extensions...)
	}
	config := &agentConfig{ConnectorID: c.ID, Name: c.Name, PollSeconds: pollSeconds, Folders: []agentFolder{}, Sources: each(declared, (*source).forAgent)}
	for _, one := range folders {
		if extensions, offered := accepted[one.Intake]; offered && one.Enabled {
			config.Folders = append(config.Folders, agentFolder{one.ID, one.Path, one.Subfolders, extensions})
		}
	}
	return config, nil
}

func (s *source) forAgent() agentSource {
	queries := make([]agentQuery, len(s.declaration.Queries))
	for index, query := range s.declaration.Queries {
		queries[index] = agentQuery{query.Key, query.Statement, append([]string{}, query.Params...)}
	}
	return agentSource{s.key, s.declaration.Kind, queries}
}

func nextRequest(w http.ResponseWriter, r *http.Request) error {
	params, err := httpapi.Query[waitQuery](r)
	if err != nil {
		return err
	}
	return byAgent(func(c *connector, w http.ResponseWriter, r *http.Request) error {
		return answerNext(c, params, w, r)
	})(w, r)
}

func answerNext(c *connector, params waitQuery, w http.ResponseWriter, r *http.Request) error {
	wait := uint32(0)
	if params.Wait != nil {
		wait = *params.Wait
	}
	claimed, declared, err := c.next(r.Context(), wait)
	if err != nil {
		return err
	}
	if claimed == nil {
		return httpapi.Empty(w)
	}
	return httpapi.Answer(w, http.StatusOK, agentRequest{claimed.ID, claimed.Source, claimed.Query, declared.Statement, claimed.Params})
}

func sendFile(c *connector, w http.ResponseWriter, r *http.Request) error {
	config, err := organization.Configuration(r.Context())
	if err != nil {
		return err
	}
	sent, err := readFile(r, config.MaxUpload())
	if err != nil {
		return err
	}
	row, err := c.receive(r.Context(), *sent)
	if err != nil {
		return err
	}
	return httpapi.Answer(w, http.StatusOK, row.shown())
}

func readFile(r *http.Request, limit int64) (*incoming, error) {
	parts, err := files.FormParts(r)
	if err != nil {
		return nil, err
	}
	fields, sent := map[string]*string{}, &incoming{}
	for {
		part, err := parts.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, files.InvalidPart(err)
		}
		if err := sent.read(part, fields, limit); err != nil {
			return nil, err
		}
	}
	if fields["folder_id"] == nil || fields["file"] == nil {
		return nil, fault.Field("invalid connector file", "file", "send folder_id and file")
	}
	sent.folderID, sent.name, sent.path = *fields["folder_id"], *fields["file"], *fields["file"]
	if fields["relative_path"] != nil {
		sent.path = *fields["relative_path"]
	}
	return sent, nil
}

func (i *incoming) read(part *multipart.Part, fields map[string]*string, limit int64) (err error) {
	key := part.FormName()
	repeated := fields[key] != nil
	switch {
	case repeated:
	case key == "file":
		name := part.FileName()
		if name == "" {
			name = key
		}
		fields[key] = &name
		i.content, err = files.PartBytes(part, limit)
		return err
	case key == "folder_id" || key == "relative_path":
		fields[key], err = files.PartText(part, longestField)
		return err
	}
	return fault.New(fault.Validation, "", "unexpected or repeated form field")
}
