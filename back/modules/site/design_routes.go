package site

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"aphel/contracts/site"
	"aphel/httpapi"
	"aphel/modules/site/blocks"
)

const longestThemeKey = 40

func designRoutes(r *httpapi.Group) {
	designing := needing(canDesign)
	r.Get("/site/designs/catalog", designing(answered(designCatalog)))
	r.Get("/site/designs/export", designing(func(w http.ResponseWriter, r *http.Request) error {
		key, content, err := exportTheme(remembering(r.Context()))
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="`+key+`-1.0.0.aphelplugin"`)
		w.Header().Set("Cache-Control", privateAnswer)
		w.WriteHeader(http.StatusOK)
		w.Write(content)
		return nil
	}))
	r.Post("/site/designs/preview", designing(func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[designInput](w, r)
		if err != nil {
			return err
		}
		page, err := previewDesign(remembering(r.Context()), &input)
		if err != nil {
			return err
		}
		return hiddenAnswer(w, page)
	}))
}

func (s *siteRuntime) packagedAt(target string) any {
	if design, themed := s.themeDesigns[target]; themed {
		return design
	}
	if design, packed := s.designs[target]; packed {
		return design
	}
	return nil
}

func (s *siteRuntime) designedRoute(known *route) object {
	key, listing := known.owner+":"+known.page.Key, known.page.Source.Kind == site.List
	candidates := []string{key}
	if listing {
		candidates = append(candidates, known.owner+":archive", known.owner+":index")
	}
	var usual, under any
	for _, candidate := range candidates {
		if usual = s.packagedAt("template:" + candidate); usual != nil {
			break
		}
	}
	variants, prefix := []any{}, "template:"+key+"@"
	for _, layer := range []map[string]object{s.designs, s.themeDesigns} {
		for _, target := range sortedKeys(layer) {
			if variant, matches := strings.CutPrefix(target, prefix); matches {
				variants = append(variants, object{"variant": variant, "default": s.packagedAt(target)})
			}
		}
	}
	if known.page.Prefix != nil {
		under = known.page.Prefix.Entity
	}
	return object{
		"key": key, "owner": known.owner, "owner_name": s.ownerName(known.owner), "page": known.page.Key, "entity": orNothing(known.page.Source.Entity),
		"listing": listing, "prefixed": known.page.Prefix != nil, "prefix_entity": under, "path": known.page.Path, "default": usual, "variants": variants,
	}
}

func withUsualParts(parts object) object {
	for _, key := range []string{"header", "footer"} {
		if _, known := parts[key]; !known {
			parts[key] = defaultPart(key)
		}
	}
	return parts
}

func designCatalog(ctx context.Context) (object, error) {
	runtime, err := activeRuntime(ctx)
	if err != nil {
		return nil, err
	}
	templates := []any{}
	for _, known := range runtime.everyRoute() {
		templates = append(templates, runtime.designedRoute(known))
	}
	return object{"templates": templates, "parts": withUsualParts(runtime.packaged("part")), "patterns": runtime.packaged("pattern")}, nil
}

func themeKey(name string) string {
	slug := strings.Trim(strings.Map(func(letter rune) rune {
		if letter >= 'a' && letter <= 'z' || letter >= '0' && letter <= '9' {
			return letter
		}
		return '_'
	}, strings.ToLower(name)), "_")
	if slug = slug[:min(len(slug), longestThemeKey)]; slug == "" {
		slug = "site"
	}
	return "theme_" + slug
}

func tomlText(text string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(text) + `"`
}

func themeManifest(key, name string) string {
	title, description := tomlText("Tema "+name), tomlText("Exportado do editor do site: estilos, templates, partes e padrões.")
	return "key = " + tomlText(key) + "\nname = " + title + "\nversion = \"1.0.0\"\napi = 1\nrequires_aphel = \">=0.1.1\"\ndescription = " + description +
		"\n\n[site.theme]\nname = " + title + "\ndescription = " + description + "\n"
}

func portableStyles(resolved any) any {
	document, _ := resolved.(object)
	fonts := document["uploaded_fonts"]
	delete(document, "uploaded_fonts")
	for _, family := range listAt(document, "families") {
		key, uploaded := strings.CutPrefix(textAt(family, "stack"), "font:")
		if !uploaded {
			continue
		}
		stack := map[string]string{"serif": "transitional", "monospace": "mono"}[textAt(fonts, key, "fallback")]
		if stack == "" {
			stack = "sans"
		}
		family.(object)["stack"] = stack
	}
	return document
}

type packedFile struct {
	name    string
	content string
}

func indented(value any) (string, error) {
	written, err := blocks.Encode(value)
	if err != nil {
		return "", err
	}
	var output bytes.Buffer
	err = json.Indent(&output, []byte(written), "", "  ")
	return output.String(), err
}

func exportTheme(ctx context.Context) (key string, content []byte, err error) {
	look, err := resolvedAppearance(ctx, nil)
	if err != nil {
		return "", nil, err
	}
	name := textAt(look, "name")
	if strings.TrimSpace(name) == "" {
		name = "Site"
	}
	copied, err := plain(look["styles"])
	if err != nil {
		return "", nil, err
	}
	sheet, err := indented(portableStyles(copied))
	if err != nil {
		return "", nil, err
	}
	key = themeKey(name)
	designs, err := packedDesigns(ctx)
	if err != nil {
		return "", nil, err
	}
	content, err = zipped(append([]packedFile{{"plugin.toml", themeManifest(key, name)}, {"site/theme/styles.json", sheet}}, designs...))
	return key, content, err
}

func packedDesigns(ctx context.Context) ([]packedFile, error) {
	kinds := []string{"template", "part", "pattern"}
	published, err := publishedDesigns(ctx, nil, kinds...)
	if err != nil {
		return nil, err
	}
	var packed []packedFile
	for _, kind := range kinds {
		for _, file := range sortedKeys(published[kind]) {
			design := published[kind][file]
			delete(design, "images")
			delete(design, "id")
			written, err := indented(design)
			if err != nil {
				return nil, err
			}
			if kind == "template" {
				file = strings.Replace(file, ":", ".", 1)
			}
			packed = append(packed, packedFile{"site/theme/" + kind + "s/" + file + ".json", written})
		}
	}
	return packed, nil
}

func zipped(packed []packedFile) ([]byte, error) {
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	for _, file := range packed {
		entry, err := archive.Create(file.name)
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write([]byte(file.content)); err != nil {
			return nil, err
		}
	}
	err := archive.Close()
	return output.Bytes(), err
}

type designInput struct {
	Target  string `json:"target"`
	Content string `json:"content"`
	Path    string `json:"path"`
}

func previewDesign(ctx context.Context, input *designInput) (*renderedPage, error) {
	kind, _, whole := strings.Cut(input.Target, ":")
	if !whole {
		kind = ""
	}
	content, err := checkedDesign(kind, input.Content)
	if err != nil {
		return nil, err
	}
	path, valid := localPath(input.Path)
	if !valid {
		return nil, invalidInput("preview needs a local path")
	}
	runtime, err := activeRuntime(ctx)
	if err != nil {
		return nil, err
	}
	return runtime.preview(ctx, &preview{design: &designPreview{input.Target, content}}, path, "no public page answers this path")
}
