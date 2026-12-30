package site

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"aphel/contracts/site"
	"aphel/modules/site/blocks"
	"aphel/modules/site/styles"
	"aphel/sitepack"

	"github.com/mitsuhiko/minijinja/minijinja-go/v3/value"
)

type builder struct {
	*siteRuntime
	ctx     context.Context
	islands map[string][]string
	paths   map[string]map[string]string
}

func newBuilder(ctx context.Context, revision, theme string) *builder {
	return &builder{
		ctx: ctx, islands: map[string][]string{}, paths: map[string]map[string]string{},
		siteRuntime: &siteRuntime{
			revision: revision, theme: theme, environment: baseEnvironment(theme),
			names: map[string]string{}, csp: map[string]site.CSP{}, designs: map[string]object{}, themeDesigns: map[string]object{},
			styles: map[string]string{}, themeVariations: map[string]namedStyles{}, themes: []themeInfo{}, blocks: []any{},
		},
	}
}

func (b *builder) skip(message string, details ...any) { slog.WarnContext(b.ctx, message, details...) }

func (b *builder) build(bundles []site.Bundle) *siteRuntime {
	for index := range bundles {
		bundle := &bundles[index]
		if problems := sitepack.Check(bundle); len(problems) > 0 {
			b.skip("skipping an invalid site bundle", "owner", bundle.Owner, "problems", problems)
			continue
		}
		b.templates(bundle)
		b.describe(bundle)
		b.pages(bundle)
	}
	bySpecificity := func(left, right *route) int { return right.pattern.MoreSpecific(left.pattern) }
	slices.SortStableFunc(b.routes, bySpecificity)
	slices.SortStableFunc(b.prefixed, bySpecificity)
	slices.SortStableFunc(b.exposures, func(left, right exposed) int {
		return strings.Compare(left.owner+"\x00"+left.Entity, right.owner+"\x00"+right.Entity)
	})
	var sheets []string
	for _, owner := range sortedKeys(b.styles) {
		sheets = append(sheets, pluginSheet(owner, b.styles[owner]))
	}
	b.environment.AddGlobal("__site_pages", value.FromAny(b.paths))
	b.environment.AddGlobal("__site_plugin_styles", value.FromAny(sheets))
	b.environment.AddGlobal("__site_islands", value.FromAny(b.islands))
	return b.siteRuntime
}

func (b *builder) templates(bundle *site.Bundle) {
	for index := range bundle.Templates {
		if template := &bundle.Templates[index]; strings.HasSuffix(template.Name, ".json") {
			b.design(bundle, template)
		}
	}
	for index := range bundle.Templates {
		template := &bundle.Templates[index]
		if _, known := b.styles[bundle.Owner]; template.Name == "site/style.css" && !known {
			b.styles[bundle.Owner] = template.Source
		}
		if !strings.HasSuffix(template.Name, ".html") {
			continue
		}
		if err := b.environment.AddTemplate(sitepack.TemplateName(bundle.Owner, template.Name), template.Source); err != nil {
			b.skip("skipping a site template", "owner", bundle.Owner, "template", template.Name, "error", err)
		}
	}
}

func (b *builder) design(bundle *site.Bundle, template *site.Template) {
	rest, inside := strings.CutPrefix(strings.TrimSuffix(template.Name, ".json"), "site/")
	slash := strings.LastIndexByte(rest, '/')
	if !inside || slash < 0 {
		return
	}
	folder, file := rest[:slash], rest[slash+1:]
	themed := folder == "theme" || strings.HasPrefix(folder, "theme/")
	switch {
	case themed && b.theme != bundle.Owner:
	case folder == "blocks":
		b.block(bundle, file, template.Source)
	case folder == "theme" && file == "styles", folder == "theme/variations":
		b.variation(bundle, template, folder == "theme", file)
	default:
		b.piece(bundle, template, strings.TrimPrefix(folder, "theme/"), file, themed)
	}
}

func (b *builder) variation(bundle *site.Bundle, template *site.Template, base bool, file string) {
	written, _ := parsed(template.Source).(object)
	name, titled := written["name"].(string)
	delete(written, "name")
	var checked any
	if written != nil {
		checked = written
	}
	found, err := styles.Validate(checked)
	switch {
	case err != nil:
		b.skip("skipping invalid theme styles", "owner", bundle.Owner, "template", template.Name, "reason", err)
	case base:
		b.themeStyles = found
	default:
		if !titled {
			name = file
		}
		b.themeVariations[file] = namedStyles{name, found}
	}
}

func (b *builder) piece(bundle *site.Bundle, template *site.Template, folder, file string, themed bool) {
	kind := map[string]string{"templates": "template", "parts": "part", "patterns": "pattern"}[folder]
	if kind == "" {
		return
	}
	normalized, err := checkedDesign(kind, template.Source)
	if err != nil {
		b.skip("skipping an invalid site design", "owner", bundle.Owner, "template", template.Name)
		return
	}
	content, _ := parsed(normalized).(object)
	content["images"] = []any{}
	key := kind + ":" + file
	switch {
	case kind == "template" && !themed:
		key = "template:" + bundle.Owner + ":" + file
	case kind == "template":
		key = "template:" + strings.Replace(file, ".", ":", 1)
	case kind == "pattern" && !themed:
		key = "pattern:" + bundle.Owner + "-" + file
	}
	if themed {
		b.themeDesigns[key] = content
	} else {
		b.designs[key] = content
	}
}

func fieldName(name string) bool {
	return name != "" && strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789_") == ""
}

func (b *builder) block(bundle *site.Bundle, name, source string) {
	template := "site/blocks/" + name + ".html"
	present := slices.ContainsFunc(bundle.Templates, func(known site.Template) bool { return known.Name == template })
	definition, err := blocks.Decode(source)
	if !fieldName(name) || !present || err != nil {
		b.skip("skipping an invalid plugin block", "owner", bundle.Owner, "block", name)
		return
	}
	fields := []any{}
	for _, declared := range listAt(definition, "fields") {
		if fieldName(textAt(declared, "key")) && slices.Contains([]string{"text", "long_text", "select", "flag", "number"}, textAt(declared, "kind")) {
			fields = append(fields, declared)
		}
	}
	wrapper, err := blocks.Encode(sitepack.TemplateName(bundle.Owner, template))
	if err == nil {
		err = b.environment.AddTemplate(site.BlockTypes+"/"+bundle.Owner+":"+name+".html", "{% include "+wrapper+" %}")
	}
	if err != nil {
		b.skip("skipping a plugin block", "owner", bundle.Owner, "block", name, "error", err)
		return
	}
	shown := object{"type": bundle.Owner + ":" + name, "owner": bundle.Owner, "fields": fields}
	for _, key := range []string{"label", "description", "icon", "context", "group"} {
		shown[key] = at(definition, key)
	}
	b.blocks = append(b.blocks, shown)
}

func (b *builder) describe(bundle *site.Bundle) {
	if bundle.Name != nil {
		b.names[bundle.Owner] = *bundle.Name
	}
	if !bundle.CSP.Empty() {
		b.csp[bundle.Owner] = bundle.CSP
	}
	if len(bundle.Islands) > 0 {
		b.islands[bundle.Owner] = bundle.Islands
	}
	if bundle.Theme != nil {
		b.themes = append(b.themes, themeInfo{bundle.Owner, bundle.Theme.Name, bundle.Theme.Description})
		if b.theme == bundle.Owner {
			b.useTheme(bundle)
		}
	}
	b.usesCustomers = b.usesCustomers || len(bundle.Account) > 0 || slices.ContainsFunc(bundle.Pages, func(page site.Page) bool { return page.NeedsCustomer() })
	for _, item := range bundle.Account {
		index := slices.IndexFunc(bundle.Pages, func(page site.Page) bool { return page.Key == item.Page })
		if index >= 0 {
			b.accountLinks = append(b.accountLinks, menuCandidate{item, bundle.Pages[index].Path})
		}
	}
	for index := range bundle.Exposures {
		b.exposures = append(b.exposures, exposed{bundle.Owner, &bundle.Exposures[index]})
	}
}

func (b *builder) useTheme(bundle *site.Bundle) {
	b.appearance = bundle.Theme.Appearance
	for source, target := range map[string]string{
		site.ThemeLayout: site.LayoutTemplate, site.ThemeNotFound: notFoundTemplate, site.ThemeError: errorTemplate,
		"site/theme/appearance.html": appearanceTemplate,
	} {
		index := slices.IndexFunc(bundle.Templates, func(known site.Template) bool { return known.Name == source })
		if index < 0 {
			continue
		}
		if err := b.environment.AddTemplate(target, bundle.Templates[index].Source); err != nil {
			b.skip("skipping a theme template", "owner", bundle.Owner, "template", source, "error", err)
		}
	}
}

func (b *builder) pages(bundle *site.Bundle) {
	paths := map[string]string{}
	for _, page := range bundle.Pages {
		pattern, err := sitepack.ParsePath(page.Path)
		if err != nil {
			continue
		}
		declared := &route{bundle.Owner, page, pattern}
		if page.Prefix != nil {
			paths[page.Key] = "/{" + site.PrefixParameter + "}" + strings.TrimRight(page.Path, "/")
			b.prefixed = append(b.prefixed, declared)
			continue
		}
		taken := slices.IndexFunc(b.routes, func(known *route) bool { return known.pattern.Shape() == pattern.Shape() })
		if taken >= 0 {
			b.skip("skipping a site page whose path is taken", "owner", bundle.Owner, "page", page.Key, "taken_by", b.routes[taken].owner)
			continue
		}
		paths[page.Key] = page.Path
		b.routes = append(b.routes, declared)
	}
	if len(paths) > 0 {
		b.paths[bundle.Owner] = paths
	}
}
