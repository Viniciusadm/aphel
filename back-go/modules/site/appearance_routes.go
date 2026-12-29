package site

import (
	"context"
	"encoding/base64"
	"net/http"
	"slices"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/publication"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
	"aphel/modules/site/styles"
	"aphel/organization"
	"aphel/payload"
)

const largestIdentity = 2 << 20

func appearanceRoutes(r *httpapi.Group) {
	r.Get("/site/blocks", inRuntime(func(s *siteRuntime, _ context.Context) (object, error) { return object{"blocks": s.blocks}, nil }))
	r.Get("/site/styles", answered(func(ctx context.Context) (object, error) {
		look, err := resolvedAppearance(ctx, nil)
		return object{"styles": look["styles"]}, err
	}))
	r.Get("/site/appearance", answered(appearanceCatalog))
	r.Post("/site/appearance/preview", func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[lookInput](w, r)
		if err != nil {
			return err
		}
		page, err := previewLook(remembering(r.Context()), &input)
		if err != nil {
			return err
		}
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		return hiddenAnswer(w, page)
	})
}

func (s *siteRuntime) offeredProperties() []property {
	offered := slices.Clone(properties)
	for index := range offered {
		if offered[index].Key != "theme" {
			continue
		}
		offered[index].Kind, offered[index].Options = "select", []string{""}
		for _, theme := range s.themes {
			offered[index].Options = append(offered[index].Options, theme.Key)
		}
	}
	return offered
}

func shownLook(look *site.Appearance) object {
	defaults, keys := look.Defaults, look.Properties
	if defaults == nil {
		defaults = object{}
	}
	if keys == nil {
		keys = []string{}
	}
	return object{"properties": keys, "defaults": defaults}
}

func themeCatalogs(ctx context.Context, runtime *siteRuntime) (object, error) {
	catalogs := object{"": shownLook(&site.Appearance{})}
	bundles, err := bundled(ctx)
	for index := range bundles {
		if known := &bundles[index]; known.Theme != nil && runtime.installed(known.Owner) {
			catalogs[known.Owner] = shownLook(&known.Theme.Appearance)
		}
	}
	return catalogs, err
}

func (s *siteRuntime) offeredVariations() (variations object, named, offered []any) {
	variations, named, offered = object{}, []any{}, []any{}
	for _, variation := range styles.Variations {
		variations[variation.Key] = variation.Styles
	}
	for _, known := range presets() {
		offered = append(offered, known)
	}
	for _, key := range sortedKeys(s.themeVariations) {
		known := s.themeVariations[key]
		variations[key] = known.styles
		named = append(named, object{"key": key, "name": known.name})
		offered = append(offered, preset{key, object{"variation": key}})
	}
	return variations, named, offered
}

func appearanceCatalog(ctx context.Context) (object, error) {
	if err := access.Require(ctx, canStyle); err != nil {
		return nil, err
	}
	config, settings, err := settingsOf(ctx)
	if err != nil {
		return nil, err
	}
	runtime, err := activeRuntime(ctx)
	if err != nil {
		return nil, err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	locale := "en"
	if profile != nil {
		locale = profile.Locale
	}
	publishing, err := enabled(ctx, publication.Key)
	if err != nil {
		return nil, err
	}
	catalogs, err := themeCatalogs(ctx, runtime)
	if err != nil {
		return nil, err
	}
	stacks := make([]any, len(styles.FontStacks))
	for index, stack := range styles.FontStacks {
		stacks[index] = object{"key": stack[0], "stack": stack[1]}
	}
	variations, named, offered := runtime.offeredVariations()
	chosen := shownLook(&runtime.appearance)
	var themeStyles any
	if runtime.themeStyles != nil {
		themeStyles = runtime.themeStyles
	}
	return object{
		"available": publishing, "properties": runtime.offeredProperties(), "presets": offered, "variations": variations,
		"theme_variations": named, "theme_styles": themeStyles, "base_styles": styles.Default(), "font_stacks": stacks,
		"targets":        []any{object{"entity": site.AppearanceEntity, "target": siteTarget, "label": nil, "path": "/"}},
		"theme_catalogs": catalogs, "theme_properties": chosen["properties"], "theme_defaults": chosen["defaults"], "themes": runtime.themes,
		"frame": object{
			"configuration": object{"site": settings},
			"overview":      object{"base_url": config.SiteBaseURL(), "default_language": locale},
		},
	}, nil
}

type lookInput struct {
	_      payload.Strict
	Empty  bool               `json:"empty,default"`
	Entity string             `json:"entity"`
	Target string             `json:"target"`
	Values any                `json:"values"`
	Path   string             `json:"path"`
	Files  map[string]*string `json:"files,default"`
}

func (l *lookInput) checked(ctx context.Context) (object, error) {
	content, err := plain(l.Values)
	if err != nil {
		return nil, err
	}
	values, err := checkedAppearance(content)
	if err != nil {
		return nil, err
	}
	for _, key := range sortedKeys(l.Files) {
		if !slices.Contains(imageKeys, key) {
			return nil, badAppearance("unsupported appearance image")
		}
		if file := l.Files[key]; file != nil {
			if values[key], err = inlineImage(ctx, *file); err != nil {
				return nil, err
			}
		}
	}
	return values, nil
}

func previewLook(ctx context.Context, input *lookInput) (*renderedPage, error) {
	if err := requireAppearance(ctx, input.Entity); err != nil {
		return nil, err
	}
	usable, err := enabled(ctx, publication.Key)
	if err != nil {
		return nil, err
	}
	if !usable {
		return nil, fault.New(fault.Validation, codeUnavailable, "enable publication to customize appearance")
	}
	values, err := input.checked(ctx)
	if err != nil {
		return nil, err
	}
	path, valid := localPath(input.Path)
	if !valid {
		return nil, invalidInput("preview needs a local path")
	}
	look := &lookPreview{target: input.Target, empty: input.Empty, values: values}
	runtime, err := previewedRuntime(ctx, look)
	if err != nil {
		return nil, err
	}
	return runtime.preview(ctx, &preview{look: look}, path, "no public page answers this path")
}

func inlineImage(ctx context.Context, written string) (string, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return "", badAppearance("invalid appearance image")
	}
	file, err := files.Readable(ctx, id)
	if err != nil {
		return "", err
	}
	if !slices.Contains(publicImages, file.Type) || file.Size > largestIdentity {
		return "", badAppearance("appearance files must be images")
	}
	content, err := file.Read(ctx)
	if err != nil {
		return "", err
	}
	return "data:" + file.Type + ";base64," + base64.StdEncoding.EncodeToString(content), nil
}
