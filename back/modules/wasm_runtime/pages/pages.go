package pages

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/contracts/site"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/payload"
	"aphel/sitepack"
)

const Folder = "site"

var documents = []string{
	"templates/", "blocks/", "parts/", "patterns/", "theme/templates/", "theme/variations/", "theme/styles.json", "theme/parts/", "theme/patterns/",
}

type builder struct {
	plugin   *manifest.Manifest
	problems []string
}

func (b *builder) add(format string, arguments ...any) {
	b.problems = append(b.problems, fmt.Sprintf(format, arguments...))
}

func Bundle(plugin *manifest.Manifest, revision string, files []bundle.File) (*site.Bundle, []string) {
	declared := plugin.Site
	if declared == nil {
		return nil, nil
	}
	b := &builder{plugin: plugin}
	built := &site.Bundle{
		Owner: plugin.Key, Name: &plugin.Name, Revision: revision, Exposures: b.exposures(), Pages: b.pages(),
		Templates: templates(files), Islands: islands(files), CSP: cspOf(&declared.CSP), Account: []site.MenuItem{},
	}
	if declared.Theme != nil {
		built.Theme = &site.Theme{
			Name: declared.Theme.Name, Description: declared.Theme.Description,
			Appearance: site.Appearance{Defaults: declared.Theme.Appearance.Defaults, Properties: declared.Theme.Appearance.Properties},
		}
	}
	for _, item := range declared.Account {
		built.Account = append(built.Account, site.MenuItem{Key: item.Key, Label: item.Label, Page: item.Page, Labels: item.Labels})
	}
	b.data()
	b.problems = append(b.problems, sitepack.Check(built)...)
	return built, b.problems
}

func cspOf(declared *manifest.CSP) site.CSP {
	return site.CSP{
		Script: declared.Script, Style: declared.Style, Image: declared.Image, Font: declared.Font, Connect: declared.Connect, Frame: declared.Frame,
	}
}

func (b *builder) exposures() []site.Exposure {
	exposed := []site.Exposure{}
	for _, public := range b.plugin.Site.Public {
		exposure := site.Exposure{
			Entity: b.plugin.RecordType(public.Entity), Fields: public.Fields, Conditions: public.Where, Images: public.Images,
		}
		if public.Filter != nil {
			if written, err := payload.Encode(public.Filter); err == nil {
				exposure.Filter = written
			}
		}
		if entity := b.plugin.Entity(exposure.Entity); entity == nil {
			b.add("site.public: %s is not an entity of this plugin", public.Entity)
		} else {
			var known []string
			if written, err := entity.Declaration(); err == nil {
				known = written.FieldKeys()
			}
			for _, field := range public.Fields {
				if !site.AlwaysPublic(field) && !slices.Contains(known, field) {
					b.add("site.public %s: %s is not a field of the entity", public.Entity, field)
				}
			}
		}
		exposed = append(exposed, exposure)
	}
	return exposed
}

func (b *builder) source(page *manifest.Page) (source site.Source, problem string) {
	label := "site.pages " + page.Key
	choices := 0
	for _, chosen := range []bool{page.Match != nil, page.List != nil, page.Where != nil} {
		if chosen {
			choices++
		}
	}
	switch {
	case page.Entity == nil && choices == 0:
		return site.Source{Kind: site.Static}, ""
	case page.Entity == nil:
		return source, label + ": match, where and list need an entity"
	case choices == 0:
		return source, label + ": a page with an entity needs match (one record by address), where (one record by condition) or list"
	case choices > 1:
		return source, label + ": use only one of match, where or list"
	}
	source.Entity = b.plugin.RecordType(*page.Entity)
	switch {
	case page.Match != nil:
		source.Kind, source.MatchField = site.Record, *page.Match
	case page.List != nil:
		source.Kind, source.Sort, source.PerPage = site.List, page.List.Sort, int(min(page.List.PerPage, uint64(site.MostPerPage)+1))
	default:
		source.Kind, source.Conditions = site.Single, *page.Where
	}
	return source, ""
}

func (b *builder) pages() []site.Page {
	pages := []site.Page{}
	for index := range b.plugin.Site.Pages {
		declared := &b.plugin.Site.Pages[index]
		source, problem := b.source(declared)
		if problem != "" {
			b.problems = append(b.problems, problem)
			continue
		}
		page := site.Page{
			Key: declared.Key, Path: declared.Path, Template: declared.Template, Source: source, Title: declared.Title,
			SEO: site.SEO{
				Description: declared.SEO.Description, Image: declared.SEO.Image, NoIndex: declared.SEO.NoIndex, Schema: declared.SEO.Schema,
				StructuredData: declared.SEO.StructuredData, Author: declared.SEO.Author, Published: declared.SEO.Published, Modified: declared.SEO.Modified,
			},
			Data: declared.Data, RequiresCustomer: declared.RequiresCustomer, CustomerField: declared.CustomerField, Feed: declared.Feed,
		}
		if prefix := declared.Prefix; prefix != nil {
			page.Prefix = &site.Prefix{Entity: b.plugin.RecordType(prefix.Entity), Field: prefix.Field, Conditions: prefix.Where, Scope: prefix.Scope}
		}
		if term := declared.Term; term != nil {
			page.Term = &site.Term{Field: term.Field, Vocabulary: term.Vocabulary}
		}
		pages = append(pages, page)
	}
	return pages
}

func (b *builder) data() {
	for index := range b.plugin.Site.Pages {
		page := &b.plugin.Site.Pages[index]
		if page.Data == nil {
			continue
		}
		segments := strings.Split(*page.Data, "/")
		for at, segment := range segments {
			if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
				segments[at] = "x"
			}
		}
		if route, _ := b.plugin.Route(manifest.OfSite, "GET", strings.Join(segments, "/")); route == nil {
			b.add("site.pages %s: data %s is not a GET route with site = true", page.Key, *page.Data)
		}
	}
}

func templated(name string) bool {
	inside, within := strings.CutPrefix(name, Folder+"/")
	if !within {
		return false
	}
	return strings.HasSuffix(name, ".html") || inside == "style.css" || strings.HasSuffix(name, ".json") &&
		slices.ContainsFunc(documents, func(folder string) bool { return strings.HasPrefix(inside, folder) })
}

func templates(files []bundle.File) []site.Template {
	found := []site.Template{}
	for _, file := range files {
		if templated(file.Path) && utf8.Valid(file.Content) {
			found = append(found, site.Template{Name: file.Path, Source: string(file.Content)})
		}
	}
	return found
}

func islands(files []bundle.File) []string {
	found := []string{}
	for _, file := range files {
		inside, within := strings.CutPrefix(file.Path, site.Islands+"/")
		name, script := strings.CutSuffix(inside, ".js")
		if within && script && !strings.Contains(name, "/") {
			found = append(found, name)
		}
	}
	return found
}

func Routes(plugin *manifest.Manifest) []string {
	declared := plugin.Site
	if declared == nil {
		return nil
	}
	var found []string
	for _, page := range declared.Pages {
		found = append(found, "GET <site>"+page.Path)
	}
	for _, route := range plugin.Routes {
		if route.Site {
			found = append(found, route.Method+" /_aphel/site/api/"+plugin.Key+route.Path)
		}
	}
	policy := cspOf(&declared.CSP)
	for _, directive := range policy.Directives() {
		for _, source := range directive.Sources {
			found = append(found, "site csp: "+directive.Name+" "+source)
		}
	}
	for _, public := range declared.Public {
		found = append(found, "site: "+plugin.RecordType(public.Entity)+" ("+strings.Join(public.Fields, ", ")+")")
	}
	return found
}
