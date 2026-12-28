package site

import (
	"context"
	"slices"
	"strings"

	"aphel/clock"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/module"
	"aphel/record"
	"aphel/sitepack"
)

type structure struct {
	Home *string  `json:"home"`
	Menu []string `json:"menu"`
}

func structureOf(settings *SiteSettings) *structure {
	found := &structure{Home: settings.Home, Menu: []string{}}
	for _, item := range everyItem(settings.Navigation) {
		if item.Target != nil {
			found.Menu = append(found.Menu, *item.Target)
		}
	}
	return found
}

func knownTarget(ctx context.Context, written string) error {
	runtime, err := activeRuntime(ctx)
	if err != nil {
		return err
	}
	wanted := parseTarget(written)
	if wanted == nil {
		return fault.New(fault.Validation, "", "target is not a page of the site")
	}
	found, err := runtime.resolve(ctx, wanted, "")
	if err == nil && found == nil {
		err = fault.New(fault.Validation, "site_target_unavailable", "the page is not published on the site")
	}
	return err
}

func optional(written *string) *string {
	if text := filled(written); text != "" {
		return &text
	}
	return nil
}

type homeInput struct {
	Target *string `json:"target"`
}

func setHome(ctx context.Context, settings *SiteSettings, input *homeInput) error {
	settings.Home = optional(input.Target)
	if settings.Home == nil {
		return nil
	}
	return knownTarget(ctx, *settings.Home)
}

type menuInput struct {
	Target string `json:"target"`
	Shown  bool   `json:"shown"`
}

func setMenuTarget(ctx context.Context, settings *SiteSettings, input *menuInput) error {
	target := strings.TrimSpace(input.Target)
	leads := func(item NavigationItem) bool { return item.Target != nil && *item.Target == target }
	if !input.Shown {
		settings.Navigation = slices.DeleteFunc(settings.Navigation, leads)
		for index := range settings.Navigation {
			settings.Navigation[index].Children = slices.DeleteFunc(settings.Navigation[index].Children, leads)
		}
		settings.Navigation = slices.DeleteFunc(settings.Navigation, func(item NavigationItem) bool {
			return item.Target == nil && item.URL == nil && len(item.Children) == 0
		})
		return nil
	}
	if slices.ContainsFunc(everyItem(settings.Navigation), func(item *NavigationItem) bool { return leads(*item) }) {
		return nil
	}
	if err := knownTarget(ctx, target); err != nil {
		return err
	}
	id := strings.ReplaceAll(clock.NewID(), "-", "")
	settings.Navigation = append(settings.Navigation, NavigationItem{ID: "nav-" + id[24:], Target: &target, Children: []NavigationItem{}})
	return nil
}

type navigationInput struct {
	Navigation []NavigationItem `json:"navigation"`
	Home       *string          `json:"home"`
}

func setNavigation(_ context.Context, settings *SiteSettings, input *navigationInput) error {
	settings.Navigation, settings.Home = input.Navigation, optional(input.Home)
	return nil
}

func embedSources(ctx context.Context) ([]embedSource, error) {
	sources, err := module.Extensions[*site.Embed](ctx)
	if err != nil {
		return nil, err
	}
	shown := make([]embedSource, len(sources))
	for index, source := range sources {
		offered, err := source.Options(ctx)
		if err != nil {
			return nil, err
		}
		shown[index] = embedSource{source.Kind, append([]site.EmbedOption{}, offered...)}
	}
	return shown, nil
}

type collectionScope struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type collection struct {
	Owner      string            `json:"owner"`
	Entity     string            `json:"entity"`
	RecordType string            `json:"record_type"`
	Label      string            `json:"label"`
	Fields     []string          `json:"fields"`
	ScopeField *string           `json:"scope_field"`
	Scopes     []collectionScope `json:"scopes"`
}

func collections(ctx context.Context) ([]collection, error) {
	runtime, err := activeRuntime(ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	shown := []collection{}
	for index := range runtime.exposures {
		one := &runtime.exposures[index]
		name, own := strings.CutPrefix(one.Entity, one.owner+".")
		if !own {
			continue
		}
		if _, err := runtime.environment.GetTemplate(sitepack.TemplateName(one.owner, site.Cards+"/"+name+".html")); err != nil {
			continue
		}
		listed := collection{Owner: one.owner, Entity: name, RecordType: one.Entity, Label: one.Entity, Fields: one.Shown(), Scopes: []collectionScope{}}
		if entity := registry.Find(one.Entity); entity != nil {
			if entity.Custom != nil {
				listed.Label = entity.Custom.Plural
			}
			if err := runtime.scopes(ctx, one.Exposure, entity, &listed); err != nil {
				return nil, err
			}
		}
		shown = append(shown, listed)
	}
	return shown, nil
}

func parentOf(exposure *site.Exposure, entity *record.Entity) (column, target string) {
	for _, relation := range entity.Relations {
		for _, path := range relation.Paths {
			if path.Kind == record.BelongsTo && exposure.Exposes(path.IDColumn) {
				return path.IDColumn, relation.Target
			}
		}
	}
	return "", ""
}

func (s *siteRuntime) scopes(ctx context.Context, exposure *site.Exposure, entity *record.Entity, listed *collection) error {
	column, target := parentOf(exposure, entity)
	parent := s.entityExposure(target)
	if column == "" || parent == nil {
		return nil
	}
	found, err := matching(ctx, parent, nil, "", mostScopes, "")
	if err != nil {
		return err
	}
	for _, one := range found {
		if id, name := textAt(one, "id"), firstText(one, "name", "title", "label"); id != "" && name != "" {
			listed.Scopes = append(listed.Scopes, collectionScope{id, name})
		}
	}
	if len(listed.Scopes) > 0 {
		listed.ScopeField = &column
	}
	return nil
}
