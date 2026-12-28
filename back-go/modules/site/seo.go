package site

import (
	"context"
	"log/slog"
	"maps"
	"strconv"
	"strings"

	"aphel/contracts/site"
	"aphel/modules/site/blocks"
)

const (
	longestSummary = 200
	schemaContext  = "https://schema.org"
)

var scriptSafe = strings.NewReplacer("<", `\u003c`, ">", `\u003e`, "&", `\u0026`)

func scriptJSON(value any) string {
	written, err := blocks.Encode(value)
	if err != nil {
		return ""
	}
	return scriptSafe.Replace(written)
}

func plainSummary(text string) string {
	collapsed := strings.Join(strings.Fields(text), " ")
	letters := []rune(collapsed)
	if len(letters) <= longestSummary {
		return collapsed
	}
	return strings.TrimSpace(string(letters[:longestSummary-1])) + "…"
}

type described struct {
	article     bool
	home        bool
	site        object
	schema      *string
	kind        site.SourceKind
	title       *string
	canonical   string
	description string
	image       string
	author      string
	published   string
	modified    string
	extra       string
}

func (d *described) schemaType(base string) string {
	if d.schema != nil {
		return *d.schema
	}
	atHome := d.home || strings.TrimRight(d.canonical, "/") == strings.TrimRight(base, "/")
	switch {
	case atHome && d.kind != site.List && !d.article:
		return "WebSite"
	case d.kind == site.Record && d.article:
		return "Article"
	case d.kind == site.List:
		return "CollectionPage"
	}
	return "WebPage"
}

func (d *described) structured() string {
	siteName, base := textAt(d.site, "name"), textAt(d.site, "base_url")
	publisher := object{"@type": "Organization", "name": siteName, "url": base + "/"}
	if logo, present := d.site["logo_url"].(string); present {
		publisher["logo"] = absoluteURL(base, logo)
	}
	schema, name := d.schemaType(base), siteName
	if d.title != nil {
		name = *d.title
	}
	data := object{"@context": schemaContext, "@type": schema, "name": name, "url": d.canonical, "inLanguage": d.site["locale"]}
	for key, value := range map[string]string{"description": d.description, "image": d.image, "datePublished": d.published, "dateModified": d.modified} {
		if value != "" {
			data[key] = value
		}
	}
	if d.modified == "" && d.published != "" {
		data["dateModified"] = d.published
	}
	if d.author != "" {
		data["author"] = object{"@type": "Person", "name": d.author}
	}
	switch schema {
	case "WebSite":
		data["publisher"] = publisher
	case "Article", "BlogPosting", "NewsArticle":
		data["headline"], data["publisher"], data["mainEntityOfPage"] = name, publisher, d.canonical
	default:
		data["isPartOf"] = object{"@type": "WebSite", "name": siteName, "url": base + "/"}
	}
	if extra, written := parsed(strings.TrimSpace(d.extra)).(object); written {
		extra = maps.Clone(extra)
		delete(extra, "@context")
		maps.Copy(data, extra)
	}
	return scriptJSON(data)
}

func breadcrumbs(prefix *prefixMatch, base, path string, title *string, canonical string) any {
	if prefix == nil {
		return nil
	}
	segment, _ := splitPath(path)
	var name string
	for _, field := range []string{"name", "title"} {
		if written, present := prefix.record[field].(string); present {
			name = written
			break
		}
	}
	if name == "" {
		return nil
	}
	items := []any{object{"@type": "ListItem", "position": 1, "name": name, "item": base + "/" + segment}}
	if strings.TrimRight(path, "/") != "/"+segment {
		if title != nil {
			name = *title
		}
		items = append(items, object{"@type": "ListItem", "position": 2, "name": name, "item": canonical})
	}
	return scriptJSON(object{"@context": schemaContext, "@type": "BreadcrumbList", "itemListElement": items})
}

func (r *rendering) describe(ctx context.Context, page object) error {
	declared := &r.found.page
	base := textAt(r.site, "base_url")
	about := &described{
		article: declared.Source.Kind == site.Record && r.found.owner != pageOwnerKey, home: r.path == "/", site: r.values["site"].(object),
		schema: declared.SEO.Schema, kind: declared.Source.Kind, canonical: base + r.path,
	}
	if number := requestedPage(r.query); number > 1 && about.kind == site.List {
		about.canonical += "?page=" + strconv.Itoa(number)
	}
	var err error
	if about.title, err = r.written(ctx, declared.Title); err != nil {
		return err
	}
	for _, part := range []struct {
		expression *string
		target     *string
	}{
		{declared.SEO.Description, &about.description}, {declared.SEO.Image, &about.image},
		{declared.SEO.Author, &about.author}, {declared.SEO.Published, &about.published}, {declared.SEO.Modified, &about.modified},
	} {
		text, err := r.written(ctx, part.expression)
		if err != nil {
			return err
		}
		*part.target = filled(text)
	}
	about.description = plainSummary(about.description)
	if about.image != "" {
		about.image = absoluteURL(base, about.image)
	}
	extra, err := r.written(ctx, declared.SEO.StructuredData)
	if err != nil {
		slog.WarnContext(ctx, "could not render the structured data", "error", err, "page", declared.Key)
	}
	about.extra = filledRaw(extra)
	kind := "website"
	if about.article {
		kind = "article"
	}
	page["title"] = nil
	if about.title != nil {
		page["title"] = *about.title
	}
	page["seo"] = object{
		"canonical": about.canonical, "description": orNothing(about.description), "image": orNothing(about.image),
		"noindex": declared.SEO.NoIndex || r.site["indexing"] == false, "type": kind, "json_ld": about.structured(),
		"author": orNothing(about.author), "published": orNothing(about.published), "modified": orNothing(about.modified),
		"breadcrumbs": breadcrumbs(r.found.prefix, base, r.path, about.title, about.canonical),
	}
	if declared.Feed {
		page["feed_url"] = r.prefix() + strings.TrimRight(r.path, "/") + "/" + site.FeedSegment
	}
	return nil
}
