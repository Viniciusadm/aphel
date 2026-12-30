package site

import (
	"context"
	"log/slog"
	"maps"

	"aphel/access"
	"aphel/contracts/publication"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/site/blocks"
	"aphel/modules/site/styles"
	"aphel/query"
	"aphel/records"
)

const (
	stateField                       = publication.Key + "_state"
	siteTarget                       = "site"
	canStyle       access.Permission = site.AppearanceEdit
	canDesign      access.Permission = site.DesignEdit
	publishedState                   = publication.Published
)

type publishedLook struct {
	id     string
	values object
	images map[string]string
}

type lookPreview struct {
	target string
	empty  bool
	values object
}

func firstRecord(ctx context.Context, kind string, filter *query.Filter) (object, error) {
	found, err := recordsWhere(ctx, kind, filter, 1)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return found[0], nil
}

func recordsWhere(ctx context.Context, kind string, filter *query.Filter, most int) ([]object, error) {
	entity, known, err := module.EnabledEntity(ctx, kind)
	if err != nil || !known {
		return nil, err
	}
	ids, _, err := query.List(ctx, entity, &query.Query{Filter: filter, Limit: most + 1})
	if err != nil {
		return nil, err
	}
	rows, err := records.Listed(ctx, entity, ids[:min(len(ids), most)])
	if err != nil {
		return nil, err
	}
	found := make([]object, len(rows))
	for index, row := range rows {
		if found[index], err = plainObject(row); err != nil {
			return nil, err
		}
	}
	return found, nil
}

func publishedAppearance(ctx context.Context) (*publishedLook, error) {
	known := memoryOf(ctx)
	known.lock.Lock()
	defer known.lock.Unlock()
	if known.looked {
		return known.appearance, nil
	}
	look, err := readAppearance(ctx)
	if err != nil {
		return nil, err
	}
	known.appearance, known.looked = look, true
	return look, nil
}

func readAppearance(ctx context.Context) (*publishedLook, error) {
	if usable, err := enabled(ctx, publication.Key); err != nil || !usable {
		return nil, err
	}
	record, err := firstRecord(asSystem(ctx), site.AppearanceEntity, query.Where("target", query.Eq, siteTarget))
	if err != nil || record == nil || textAt(record, stateField) != publishedState {
		return nil, err
	}
	written, present := record["values"].(string)
	if !present {
		written = "{}"
	}
	decoded, err := blocks.Decode(written)
	if err != nil {
		return nil, fault.New(fault.Internal, "", err.Error())
	}
	values, _ := decoded.(object)
	look := &publishedLook{id: textAt(record, "id"), values: values, images: map[string]string{}}
	for _, key := range imageKeys {
		if file := textAt(record, key); file != "" {
			look.images[key] = file
		}
	}
	return look, nil
}

func resolvedAppearance(ctx context.Context, preview *lookPreview) (object, error) {
	if preview != nil {
		return resolveAppearance(ctx, preview)
	}
	known := memoryOf(ctx)
	if known.resolved == nil {
		resolved, err := resolveAppearance(ctx, nil)
		if err != nil {
			return nil, err
		}
		known.resolved = resolved
	}
	return maps.Clone(known.resolved), nil
}

func previewedRuntime(ctx context.Context, preview *lookPreview) (*siteRuntime, error) {
	if preview == nil {
		return activeRuntime(ctx)
	}
	theme, chosen := preview.values["theme"].(string)
	if !chosen {
		_, settings, err := settingsOf(ctx)
		if err != nil {
			return nil, err
		}
		theme = filledRaw(settings.Theme)
	}
	return runtimeWith(ctx, theme)
}

func filledRaw(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func resolveAppearance(ctx context.Context, preview *lookPreview) (object, error) {
	_, settings, err := settingsOf(ctx)
	if err != nil {
		return nil, err
	}
	runtime, err := previewedRuntime(ctx, preview)
	if err != nil {
		return nil, err
	}
	values := shownProperties()
	values["tagline"] = nil
	if settings.Tagline != nil {
		values["tagline"] = *settings.Tagline
	}
	usual := object{}
	if len(runtime.appearance.Defaults) > 0 {
		if usual, err = plainObject(runtime.appearance.Defaults); err != nil {
			return nil, err
		}
	}
	if usual, err = checkedAppearance(usual); err != nil {
		return nil, err
	}
	themeStyles, siteStyles := usual["styles"], any(nil)
	maps.Copy(values, usual)
	layer, err := appearanceLayer(ctx, preview)
	if err != nil {
		return nil, err
	}
	if chosen, present := layer["styles"]; present {
		siteStyles = chosen
	}
	maps.Copy(values, layer)
	variation := runtime.variationStyles(textAt(values, "variation"))
	resolved := styles.Resolve(runtime.themeStyles, checkedStyles(ctx, themeStyles), variation, checkedStyles(ctx, siteStyles))
	if usable, err := enabled(ctx, publication.Key); err != nil {
		return nil, err
	} else if usable {
		if resolved["uploaded_fonts"], err = uploadedFonts(ctx); err != nil {
			return nil, err
		}
	}
	values["styles"] = resolved
	values["styles_url"], err = keepSheet(ctx, styles.Compile(resolved))
	return values, err
}

func appearanceLayer(ctx context.Context, preview *lookPreview) (object, error) {
	usable, err := enabled(ctx, publication.Key)
	if err != nil || !usable {
		return nil, err
	}
	if preview != nil && preview.target == siteTarget {
		return preview.values, nil
	}
	look, err := publishedAppearance(ctx)
	if err != nil || look == nil {
		return nil, err
	}
	var written any
	if look.values != nil {
		written = look.values
	}
	checked, err := checkedAppearance(written)
	if err != nil {
		return nil, err
	}
	layer := maps.Clone(checked)
	for key, file := range look.images {
		layer[key] = publicBase + "/appearance/" + site.AppearanceEntity + "/" + look.id + "/" + key + "?v=" + file
	}
	return layer, nil
}

func (s *siteRuntime) variationStyles(key string) object {
	if known, themed := s.themeVariations[key]; themed {
		return known.styles
	}
	found, _ := styles.VariationOf(key)
	return found
}

func checkedStyles(ctx context.Context, layer any) object {
	if layer == nil {
		return nil
	}
	checked, err := styles.Validate(layer)
	if err != nil {
		slog.WarnContext(ctx, "ignoring invalid site styles", "reason", err)
		return nil
	}
	return checked
}

func (f *frameContext) apply(site, look object) error {
	settings := *f.settings
	for _, key := range []string{"header", "footer", "translations"} {
		if look[key] == nil {
			continue
		}
		if err := settings.frame(key, look[key]); err != nil {
			return fault.New(fault.Internal, "", err.Error())
		}
	}
	if tagline, present := look["tagline"]; present {
		settings.Tagline = nil
		if text, isText := tagline.(string); isText {
			settings.Tagline = &text
		}
	}
	name := textAt(look, "name")
	if name = filled(&name); name != "" {
		site["name"] = name
	}
	if logo := textAt(look, "logo"); logo != "" {
		site["logo_url"] = logo
	}
	texts := settings.textsIn(textAt(site, "locale"))
	within := &prefixes{textAt(site, "prefix"), textAt(site, "mount"), f.tools}
	site["tagline"] = settings.shownTagline(texts)
	site["header"] = settings.shownHeader(texts, within)
	site["footer"] = settings.shownFooter(texts, within, "")
	return nil
}
