package site

import (
	"context"
	"encoding/base64"
	"log/slog"
	"slices"
	"strings"

	"aphel/contracts/site"
	"aphel/module"
	"aphel/modules/site/blocks"
	"aphel/payload"
	"aphel/sitepack"

	minijinja "github.com/mitsuhiko/minijinja/minijinja-go/v3"
)

const (
	markerStart   = "<!--aphel:defer:"
	markerEnd     = "-->"
	mostDeferred  = 20
	longestList   = 24
	usualList     = 6
	newestRecords = "-created_at"
	deferredEmbed = "embed"
	deferredList  = "list"
)

type deferred struct {
	Kind       string         `json:"kind"`
	Source     string         `json:"source,default"`
	Key        string         `json:"key,default"`
	Owner      string         `json:"owner,default"`
	Entity     string         `json:"entity,default"`
	Sort       *string        `json:"sort"`
	Limit      int            `json:"limit,default"`
	Conditions map[string]any `json:"conditions,default"`
	Exclude    *string        `json:"exclude"`
	Heading    *string        `json:"heading"`
	Blocks     []any          `json:"blocks,default"`
}

func (d *deferred) marker() string {
	if d.Conditions == nil {
		d.Conditions = object{}
	}
	if d.Blocks == nil {
		d.Blocks = []any{}
	}
	written, err := payload.Encode(d)
	if err != nil {
		return ""
	}
	return markerStart + base64.RawURLEncoding.EncodeToString(written) + markerEnd
}

type filledPart struct {
	html string
	tags []string
	live bool
}

type filler struct {
	runtime     *siteRuntime
	site        object
	translation string
}

func (f *filler) fill(ctx context.Context, html string) filledPart {
	var output strings.Builder
	var whole filledPart
	for count := 1; ; count++ {
		before, after, found := strings.Cut(html, markerStart)
		output.WriteString(before)
		if !found {
			break
		}
		encoded, rest, closed := strings.Cut(after, markerEnd)
		if html = rest; !closed {
			output.WriteString(after)
			break
		}
		var wanted deferred
		written, err := base64.RawURLEncoding.DecodeString(encoded)
		if count > mostDeferred || err != nil || payload.Decode(written, &wanted) != nil {
			continue
		}
		part, err := f.part(ctx, &wanted)
		if err != nil {
			slog.WarnContext(ctx, "could not fill a deferred part of a site page", "error", err, "kind", wanted.Kind, "source", wanted.Source, "entity", wanted.Entity)
			continue
		}
		output.WriteString(part.html)
		whole.tags, whole.live = append(whole.tags, part.tags...), whole.live || part.live
	}
	whole.html = output.String()
	return whole
}

func (f *filler) part(ctx context.Context, wanted *deferred) (filledPart, error) {
	if wanted.Kind == deferredEmbed {
		return f.embed(ctx, wanted)
	}
	return f.list(ctx, wanted)
}

func (f *filler) embed(ctx context.Context, wanted *deferred) (filledPart, error) {
	empty := filledPart{live: true}
	if !site.ValidEmbedKey(wanted.Key) {
		return empty, nil
	}
	sources, err := module.Extensions[*site.Embed](ctx)
	if err != nil {
		return empty, err
	}
	index := slices.IndexFunc(sources, func(source *site.Embed) bool { return source.Kind == wanted.Source })
	if index < 0 {
		return empty, nil
	}
	shown, err := sources[index].Render(ctx, wanted.Key, site.EmbedPlace{
		Mount: textAt(f.site, "mount"), Prefix: textAt(f.site, "prefix"), Locale: textAt(f.site, "locale"),
	})
	if err != nil || shown == nil {
		return empty, err
	}
	return filledPart{shown.HTML, shown.Tags, true}, nil
}

func sortOf(wanted *string, exposure *site.Exposure) string {
	dated := "created_at"
	if exposure.Exposes(publishedAt) {
		dated = publishedAt
	}
	written := filledRaw(wanted)
	switch written {
	case "":
		return newestRecords
	case "newest":
		return "-" + dated
	case "oldest":
		return dated
	}
	for field := range strings.SplitSeq(written, ",") {
		if field = strings.TrimLeft(strings.TrimSpace(field), "-+"); field == "" || !exposure.Exposes(field) {
			return newestRecords
		}
	}
	return written
}

func (f *filler) list(ctx context.Context, wanted *deferred) (filledPart, error) {
	kind, name := wanted.Owner+"."+wanted.Entity, queryTemplate
	if len(wanted.Blocks) == 0 {
		name = sitepack.TemplateName(wanted.Owner, site.Cards+"/"+wanted.Entity+".html")
	}
	exposure := f.runtime.exposure(wanted.Owner, kind)
	if exposure == nil {
		return filledPart{}, nil
	}
	template, err := f.runtime.environment.GetTemplate(name)
	if err != nil {
		return filledPart{}, nil
	}
	for field := range wanted.Conditions {
		if !exposure.Exposes(field) {
			return filledPart{}, nil
		}
	}
	found, err := f.records(ctx, exposure, wanted)
	if err != nil {
		return filledPart{}, err
	}
	if err := f.runtime.annotatePrefixes(ctx, kind, found); err != nil {
		return filledPart{}, err
	}
	tags, err := annotateTerms(ctx, exposure, found)
	if err != nil {
		return filledPart{}, err
	}
	tags = append([]string{entityTag(kind)}, tags...)
	f.runtime.annotateAddresses(kind, found, textAt(f.site, "prefix"))
	if err := attachImages(ctx, exposure, found); err != nil {
		return filledPart{}, err
	}
	cards := f.cards(ctx, template, wanted, found)
	if cards == "" {
		return filledPart{tags: tags}, nil
	}
	heading := ""
	if wanted.Heading != nil {
		heading = `<h2 class="site-list-heading">` + minijinja.EscapeHTML(*wanted.Heading) + "</h2>"
	}
	return filledPart{html: heading + `<ul class="site-list site-list-` + wanted.Owner + "-" + wanted.Entity + `">` + cards + "</ul>", tags: tags}, nil
}

func (f *filler) records(ctx context.Context, exposure *site.Exposure, wanted *deferred) ([]object, error) {
	limit := min(max(wanted.Limit, 1), longestList)
	most := limit
	if wanted.Exclude != nil {
		most++
	}
	found, err := matching(ctx, exposure, wanted.Conditions, sortOf(wanted.Sort, exposure), most, f.translation)
	if err != nil || wanted.Exclude == nil {
		return found, err
	}
	found = slices.DeleteFunc(found, func(record object) bool { return textAt(record, "id") == *wanted.Exclude })
	return found[:min(len(found), limit)], nil
}

func (f *filler) cards(ctx context.Context, template *minijinja.Template, wanted *deferred, found []object) string {
	var shown any
	if len(wanted.Blocks) > 0 {
		if converted, err := blocksOf(wanted.Blocks); err == nil {
			shown = converted
		}
	}
	var cards strings.Builder
	for _, record := range found {
		card, err := template.RenderCtx(ctx, object{
			"site": f.site, "record": record, "page": object{"owner": wanted.Owner, "key": "card"}, "customer": nil, "__item_blocks": shown,
		})
		if err != nil {
			slog.WarnContext(ctx, "could not render a site card", "error", err, "owner", wanted.Owner, "entity", wanted.Entity)
			continue
		}
		cards.WriteString(`<li class="site-list-item">` + card + "</li>")
	}
	return cards.String()
}

func blocksOf(items []any) (any, error) {
	written, err := blocks.Encode(items)
	if err != nil {
		return nil, err
	}
	return blocks.Decode(written)
}
