package guest

import (
	"bytes"
	"context"
	"io"
	"slices"
	"strings"

	"aphel/clock"
	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
)

const (
	largestRead  = 25 << 20
	mostFiles    = 200
	largestRaw   = 10 << 20
	longestName  = 120
	letterDigits = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
)

var rawTypes = []string{
	"text/csv", "text/plain", "text/calendar", "application/pdf", "application/json", "application/zip", "application/octet-stream", "image/png", "image/jpeg",
}

type fileView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"content_type"`
	Size      int64  `json:"size"`
	Checksum  string `json:"checksum"`
	CreatedAt string `json:"created_at"`
	Path      string `json:"download_path"`
}

func viewOf(file *files.File) fileView {
	return fileView{file.ID, file.Name, file.Type, file.Size, file.Checksum, clock.Offset(file.CreatedAt.Time), "/api/v1/files/" + file.ID + "/download"}
}

func (c *call) uploadFile(ctx context.Context, kind, id, name string, content []byte) (string, error) {
	target, err := files.ParseRecord(kind, id)
	if err != nil {
		return "", err
	}
	saved, err := files.Save(ctx, files.Upload{Name: name, Content: content, AttachTo: &target, DataXML: true})
	if err != nil {
		return "", err
	}
	return encoded(viewOf(&saved.File))
}

func (c *call) readFile(ctx context.Context, id string) ([]any, error) {
	file, err := files.Readable(ctx, id)
	if err != nil {
		return nil, err
	}
	tooLarge := fault.Newf(fault.TooLarge, "plugin_file_too_large", "plugins can read files of up to %d bytes", largestRead)
	if file.Size > largestRead {
		return nil, tooLarge
	}
	opened, err := file.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer opened.Close()
	content := bytes.NewBuffer(make([]byte, 0, file.Size))
	if _, err := io.Copy(content, io.LimitReader(opened, largestRead+1)); err != nil {
		return nil, fault.Wrap(err, "could not read a stored file")
	}
	if content.Len() > largestRead {
		return nil, tooLarge
	}
	described, err := encoded(viewOf(file))
	return []any{described, content.Bytes()}, err
}

func attached(ctx context.Context, kind, id string) ([]files.Attachment, error) {
	target, err := files.ParseRecord(kind, id)
	if err != nil {
		return nil, err
	}
	_, found, err := files.Attachments(ctx, target, httpapi.Page{Number: 1, Size: mostFiles})
	return found, err
}

func (c *call) listFiles(ctx context.Context, kind, id string) (string, error) {
	found, err := attached(ctx, kind, id)
	if err != nil {
		return "", err
	}
	views := make([]fileView, len(found))
	for index := range found {
		views[index] = viewOf(&found[index].File)
	}
	return encoded(views)
}

func (c *call) detachFile(ctx context.Context, kind, id, file string) (nothing, error) {
	found, err := attached(ctx, kind, id)
	if err != nil {
		return nothing{}, err
	}
	at := slices.IndexFunc(found, func(known files.Attachment) bool { return known.File.ID == file })
	if at < 0 {
		return nothing{}, fault.New(fault.NotFound, "file_not_found", "the record has no such file")
	}
	return nothing{}, files.Detach(ctx, found[at].ID)
}

func (c *call) respondBytes(_ context.Context, kind string, name *string, content []byte) (nothing, error) {
	if !c.route {
		return nothing{}, fault.New(fault.Conflict, "plugin_raw_body_outside_route", "respond-bytes is only available while handling a route")
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	base, _, _ := strings.Cut(kind, ";")
	if !slices.Contains(rawTypes, strings.TrimSpace(base)) {
		return nothing{}, fault.New(fault.Validation, "plugin_raw_body_invalid", "the content type must be one of "+strings.Join(rawTypes, ", "))
	}
	if len(content) > largestRaw {
		return nothing{}, fault.Newf(fault.TooLarge, "plugin_raw_body_too_large", "a route body is limited to %d bytes", largestRaw)
	}
	c.raw = &RawBody{ContentType: kind, Content: content}
	if name != nil {
		c.raw.Name = safeName(*name)
	}
	return nothing{}, nil
}

func safeName(name string) string {
	kept := strings.Map(func(letter rune) rune {
		if strings.ContainsRune(letterDigits+".-_", letter) {
			return letter
		}
		return -1
	}, name)
	return kept[:min(len(kept), longestName)]
}
