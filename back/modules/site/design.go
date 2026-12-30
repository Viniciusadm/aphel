package site

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"

	"aphel/contracts/publication"
	"aphel/contracts/site"
	"aphel/files"
	"aphel/query"
)

const (
	mostDesigns = 200
	fontCaching = immutable
)

type designPreview struct {
	target  string
	content string
}

func designs(ctx context.Context, filter *query.Filter, most int) ([]object, error) {
	return recordsWhere(asSystem(ctx), site.DesignEntity, filter, most)
}

func designWith(ctx context.Context, id string) (object, error) {
	return firstRecord(asSystem(ctx), site.DesignEntity, query.Where("id", query.Eq, id))
}

func shapedDesign(record object, content string, images []any) object {
	shaped, isObject := parsed(content).(object)
	if !isObject {
		shaped = object{}
	}
	shaped["id"], shaped["name"], shaped["images"] = textAt(record, "id"), record["name"], images
	return shaped
}

func publishedContent(record object, preview *designPreview) (string, bool) {
	if preview != nil && preview.target == textAt(record, "target") {
		return preview.content, true
	}
	if textAt(record, stateField) != publication.Published {
		return "", false
	}
	content, written := record["content"].(string)
	return content, written
}

func publishedDesigns(ctx context.Context, preview *designPreview, kinds ...string) (map[string]map[string]object, error) {
	found := map[string]map[string]object{}
	for _, kind := range kinds {
		found[kind] = map[string]object{}
	}
	if usable, err := enabled(ctx, publication.Key); err != nil || !usable {
		return found, err
	}
	wanted := make([]any, len(kinds))
	for index, kind := range kinds {
		wanted[index] = kind
	}
	rows, err := designs(ctx, query.Where("kind", query.In, wanted), mostDesigns*len(kinds))
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, row := range rows {
		if _, shown := publishedContent(row, preview); shown && textAt(row, "kind") != "menu" {
			ids = append(ids, textAt(row, "id"))
		}
	}
	images, err := imagesOf(ctx, site.DesignEntity, ids...)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		content, shown := publishedContent(row, preview)
		if !shown {
			continue
		}
		kind := textAt(row, "kind")
		_, key, _ := strings.Cut(textAt(row, "target"), ":")
		if kind == "menu" {
			found[kind][key] = object{"name": row["name"], "items": parsed(content)}
			continue
		}
		found[kind][key] = shapedDesign(row, content, images[textAt(row, "id")])
	}
	return found, nil
}

func designPublished(ctx context.Context, id string) (bool, error) {
	record, err := designWith(ctx, id)
	return textAt(record, stateField) == publication.Published, err
}

func (p *designPreview) apply(shown object) {
	kind, key, whole := strings.Cut(p.target, ":")
	collection := map[string]string{"part": "parts", "pattern": "patterns", "menu": "menus"}[kind]
	if !whole || collection == "" {
		return
	}
	known, isObject := shown[collection].(object)
	if !isObject {
		known = object{}
	}
	known = maps.Clone(known)
	shown[collection] = known
	if kind == "menu" {
		known[key] = object{"name": key, "items": parsed(p.content)}
		return
	}
	design, isObject := parsed(p.content).(object)
	if !isObject {
		design = object{}
	}
	design["images"] = listAt(known, key, "images")
	if design["images"].([]any) == nil {
		design["images"] = []any{}
	}
	known[key] = design
}

func defaultPart(key string) object {
	if key != "header" && key != "footer" {
		return nil
	}
	normalized, err := checkedDesign("part", themeFile("parts/"+key+".json"))
	if err != nil {
		return nil
	}
	part, _ := parsed(normalized).(object)
	part["images"] = []any{}
	return part
}

func localizedMenu(items any, prefix, current string) []any {
	list, _ := items.([]any)
	shown := make([]any, len(list))
	for index, item := range list {
		address := textAt(item, "url")
		if onSite(address) {
			address = prefix + address
		}
		children := localizedMenu(at(item, "children"), prefix, current)
		active := address == prefix+current || slices.ContainsFunc(children, func(child any) bool { return at(child, "active") == true })
		shown[index] = object{"label": at(item, "label"), "url": address, "active": active, "children": children}
	}
	return shown
}

func (s *siteRuntime) packaged(kind string) object {
	found := object{}
	for _, layer := range []map[string]object{s.designs, s.themeDesigns} {
		for target, design := range layer {
			if key, matches := strings.CutPrefix(target, kind+":"); matches {
				found[key] = design
			}
		}
	}
	return found
}

func overlaid(base object, over map[string]object) object {
	for key, design := range over {
		base[key] = design
	}
	return base
}

func decorate(ctx context.Context, runtime *siteRuntime, shown object, prefix, current string) error {
	published, err := publishedDesigns(ctx, nil, "part", "menu", "pattern")
	if err != nil {
		return err
	}
	parts := withUsualParts(overlaid(runtime.packaged("part"), published["part"]))
	menus := object{}
	for key, menu := range published["menu"] {
		menus[key] = object{"name": menu["name"], "items": localizedMenu(menu["items"], prefix, current)}
	}
	shown["parts"], shown["menus"], shown["patterns"] = parts, menus, overlaid(runtime.packaged("pattern"), published["pattern"])
	return nil
}

func shapedTemplate(ctx context.Context, record object, content string) (object, error) {
	id := textAt(record, "id")
	images, err := imagesOf(ctx, site.DesignEntity, id)
	if err != nil {
		return nil, err
	}
	return shapedDesign(record, content, images[id]), nil
}

func templatesAt(ctx context.Context, keys []string) (map[string]object, error) {
	found := map[string]object{}
	if usable, err := enabled(ctx, publication.Key); err != nil || !usable {
		return found, err
	}
	targets := make([]any, len(keys))
	for index, key := range keys {
		targets[index] = "template:" + key
	}
	rows, err := designs(ctx, query.Where("target", query.In, targets), len(targets))
	for _, row := range rows {
		found[textAt(row, "target")] = row
	}
	return found, err
}

func (s *siteRuntime) designAt(ctx context.Context, known map[string]object, keys []string, preview *designPreview) (object, error) {
	for _, key := range keys {
		target := "template:" + key
		if record := known[target]; preview != nil && preview.target == target {
			return shapedTemplate(ctx, record, preview.content)
		} else if content, shown := publishedContent(record, nil); shown {
			return shapedTemplate(ctx, record, content)
		}
		if design, themed := s.themeDesigns[target]; themed {
			return design, nil
		}
		if design, packed := s.designs[target]; packed {
			return design, nil
		}
	}
	return nil, nil
}

func uploadedFonts(ctx context.Context) (object, error) {
	published, err := publishedDesigns(ctx, nil, "font")
	if err != nil {
		return nil, err
	}
	fonts := object{}
	for key, font := range published["font"] {
		faces := []any{}
		for _, face := range listAt(font, "faces") {
			faces = append(faces, object{
				"url":    publicBase + "/fonts/" + textAt(font, "id") + "/" + textAt(face, "file"),
				"weight": at(face, "weight"), "style": at(face, "style"),
			})
		}
		fonts[key] = object{"family": font["family"], "fallback": font["fallback"], "faces": faces}
	}
	return fonts, nil
}

func fontFile(ctx context.Context, id, wanted string) (*files.File, error) {
	record, err := designWith(ctx, id)
	if err != nil || textAt(record, "kind") != "font" || textAt(record, stateField) != publication.Published {
		return nil, err
	}
	listed := slices.ContainsFunc(listAt(parsed(textAt(record, "content")), "faces"), func(face any) bool { return textAt(face, "file") == wanted })
	if !listed {
		return nil, nil
	}
	file, err := files.Readable(asSite(ctx), wanted)
	if err != nil || file.Type != "font/woff2" && file.Type != "font/woff" {
		return nil, err
	}
	return file, nil
}

func serveFont(w http.ResponseWriter, r *http.Request, id, wanted string) (bool, error) {
	file, err := fontFile(r.Context(), id, wanted)
	if err != nil || file == nil {
		return false, err
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	return true, serveFile(w, r, file, fontCaching)
}
