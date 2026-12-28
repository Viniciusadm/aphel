package site

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"aphel/clock"
	"aphel/contracts/publication"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/files"
	"aphel/module"
	"aphel/organization"
	"aphel/records"
)

var identityTypes = []string{"image/png", "image/jpeg", "image/webp", "image/gif", "image/x-icon", "image/vnd.microsoft.icon"}

func notFound(w http.ResponseWriter) { w.WriteHeader(http.StatusNotFound) }

func serveFile(w http.ResponseWriter, r *http.Request, file *files.File, caching string) error {
	content, err := file.Open(r.Context())
	if err != nil {
		return err
	}
	defer content.Close()
	header := w.Header()
	header.Set("Content-Type", file.Type)
	header.Set("Cache-Control", caching)
	header.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, content); err != nil {
		slog.WarnContext(r.Context(), "could not send a site file", "error", err)
	}
	return nil
}

func logoFile(ctx context.Context) (*files.File, error) {
	profile, err := organization.Find(ctx)
	if err != nil || profile == nil {
		return nil, err
	}
	id := profile.Logo
	if id == nil {
		id = profile.Icon
	}
	if id == nil {
		return nil, nil
	}
	file, err := files.Readable(asSite(ctx), *id)
	if err != nil || !strings.HasPrefix(file.Type, "image/") {
		return nil, err
	}
	return file, nil
}

func serveLogo(w http.ResponseWriter, r *http.Request) {
	file, err := logoFile(r.Context())
	if err == nil && file != nil {
		err = serveFile(w, r, file, daily)
	}
	if err != nil {
		slog.WarnContext(r.Context(), "could not serve the site logo", "error", err)
	}
	if err != nil || file == nil {
		notFound(w)
	}
}

func fromContent[T any](ctx context.Context, read func(site.Content) (T, error), found func(T) bool) (none T, known bool, err error) {
	sources, err := module.Extensions[site.Content](ctx)
	if err != nil {
		return none, false, err
	}
	for _, source := range sources {
		content, err := read(source)
		if err != nil {
			return none, false, err
		}
		if found(content) {
			return content, true, nil
		}
	}
	return none, false, nil
}

func serveThemeFile(w http.ResponseWriter, r *http.Request, rest string) {
	owner, path, whole := strings.Cut(rest, "/")
	if !whole {
		notFound(w)
		return
	}
	content, known, err := fromContent(r.Context(), func(source site.Content) (*site.Asset, error) {
		return source.Asset(r.Context(), owner, path)
	}, func(found *site.Asset) bool { return found != nil })
	if err != nil {
		slog.WarnContext(r.Context(), "could not serve a theme file", "error", err, "owner", owner, "path", path)
	}
	if !known {
		notFound(w)
		return
	}
	asset(w, content.Type, hourly, content.Content)
}

func identityFile(ctx context.Context, path string) (*files.File, error) {
	parts := strings.Split(path, "/")
	if len(parts) != 3 || parts[0] != site.AppearanceEntity || !slices.Contains(imageKeys, parts[2]) {
		return nil, nil
	}
	if usable, err := enabled(ctx, publication.Key); err != nil || !usable {
		return nil, err
	}
	id, valid := clock.ParseID(parts[1])
	if !valid {
		return nil, fault.New(fault.Validation, "", "invalid appearance record")
	}
	entity, known, err := module.EnabledEntity(ctx, site.AppearanceEntity)
	if err != nil || !known {
		return nil, err
	}
	ctx = asSite(ctx)
	values, err := records.Load(ctx, entity, id)
	if err != nil || values == nil {
		return nil, err
	}
	shown, err := plainObject(values)
	if err != nil || textAt(shown, stateField) != publication.Published || textAt(shown, parts[2]) == "" {
		return nil, err
	}
	file, err := files.Readable(ctx, textAt(shown, parts[2]))
	if err != nil || !slices.Contains(identityTypes, file.Type) {
		return nil, err
	}
	return file, nil
}

func serveIdentityFile(w http.ResponseWriter, r *http.Request, path string) {
	file, err := identityFile(r.Context(), path)
	if err == nil && file != nil {
		err = serveFile(w, r, file, privateAnswer)
	}
	switch {
	case err != nil:
		slog.WarnContext(r.Context(), "could not serve appearance image", "error", err)
		w.WriteHeader(http.StatusServiceUnavailable)
	case file == nil:
		notFound(w)
	}
}
