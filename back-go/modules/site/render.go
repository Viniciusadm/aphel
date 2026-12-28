package site

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"aphel/contracts/site"
	"aphel/fault"
	"aphel/query"
	"aphel/sitepack"
)

const longestVariant = 64

type rendered struct {
	html     string
	tags     []string
	live     bool
	location string
}

type rendering struct {
	*siteRuntime
	*siteContext
	found      *foundRoute
	path       string
	query      string
	preview    *preview
	customer   *site.Customer
	parameters map[string]string
	values     object
	tags       []string
	live       bool
	listing    object
	template   object
	chosen     bool
}

func requestedPage(query string) int {
	for pair := range strings.SplitSeq(query, "&") {
		if name, value, paired := strings.Cut(pair, "="); paired && name == "page" {
			if page, err := strconv.ParseUint(value, 10, 63); err == nil && page >= 1 {
				return int(page)
			}
			return 1
		}
	}
	return 1
}

func (r *rendering) prefix() string { return textAt(r.site, "prefix") }

func (r *rendering) restriction() *restriction {
	if field := r.found.page.CustomerField; field != nil && r.customer != nil {
		return &restriction{*field, r.customer.ID}
	}
	return r.found.prefix.restriction()
}

func (r *rendering) exposed() (*site.Exposure, error) {
	entity := r.found.page.Source.Entity
	exposure := r.exposure(r.found.owner, entity)
	if exposure == nil {
		return nil, fault.New(fault.Internal, "", entity+" is not public")
	}
	return exposure, nil
}

func inheritedLimit(value any) (int, bool) {
	items, _ := value.([]any)
	for _, block := range items {
		if textAt(block, "type") == "query" && textAt(block, "source") != "custom" {
			limit, err := strconv.ParseUint(textAt(block, "limit"), 10, 63)
			return int(limit), err == nil
		}
		if limit, found := inheritedLimit(at(block, "children")); found {
			return limit, true
		}
	}
	return 0, false
}

func variantOf(record object) string {
	variant, present := record["template"]
	if !present && at(record, "vocabulary") != nil {
		variant = record["slug"]
	}
	if text, written := variant.(string); written && len(text) <= longestVariant {
		return text
	}
	return ""
}

func (r *rendering) templateKeys(variant string) []string {
	base := r.found.owner + ":" + r.found.page.Key
	var keys []string
	if variant != "" {
		keys = append(keys, base+"@"+variant)
	}
	keys = append(keys, base)
	if r.found.page.Source.Kind == site.List {
		keys = append(keys, r.found.owner+":archive", r.found.owner+":index")
	}
	return keys
}

func (r *rendering) chooseTemplate(ctx context.Context, record object) error {
	if r.chosen {
		return nil
	}
	variant := variantOf(record)
	keys := r.templateKeys(variant)
	known, err := templatesAt(ctx, keys)
	if err != nil {
		return err
	}
	r.chosen = true
	if r.template, err = r.designAt(ctx, known, keys, r.preview.chosenDesign()); err != nil || r.found.page.Source.Kind != site.List {
		return err
	}
	if r.listing = r.template; variant != "" {
		r.listing, err = r.designAt(ctx, known, keys[1:], r.preview.chosenDesign())
	}
	return err
}

func (r *rendering) run(ctx context.Context) (*rendered, error) {
	page := &r.found.page
	r.parameters = make(map[string]string, len(r.found.parameters))
	for name, value := range r.found.parameters {
		r.parameters[name] = decodedSegment(value)
	}
	if err := r.surround(ctx); err != nil {
		return nil, err
	}
	if page.Data != nil {
		known, err := r.loadData(ctx, *page.Data)
		if err != nil || !known {
			return nil, err
		}
	}
	load := map[site.SourceKind]func(context.Context) (*rendered, bool, error){
		site.Record: r.loadRecord, site.Single: r.loadSingle, site.List: r.loadList,
	}[page.Source.Kind]
	if load != nil {
		if moved, shown, err := load(ctx); err != nil || !shown {
			return moved, err
		}
	}
	return r.finish(ctx)
}

func (r *rendering) surround(ctx context.Context) error {
	shown := object{}
	for key, value := range r.site {
		shown[key] = value
	}
	if look := r.preview.chosenLook(); look != nil {
		resolved, err := resolvedAppearance(ctx, look)
		if err != nil {
			return err
		}
		_, settings, err := settingsOf(ctx)
		if err != nil {
			return err
		}
		tools, _ := shown["tools"].([]string)
		if err := (&frameContext{settings, tools}).apply(shown, resolved); err != nil {
			return err
		}
		shown["appearance"] = resolved
	}
	if design := r.preview.chosenDesign(); design != nil {
		design.apply(shown)
	}
	r.values = object{"site": shown, "customer": r.siteContext.customer}
	if prefix := r.found.prefix; prefix != nil {
		r.values["prefix"] = prefix.record
		r.tags = append(r.tags, entityTag(prefix.entity), recordTag(prefix.entity, prefix.id))
	}
	return nil
}

func (r *rendering) loadData(ctx context.Context, address string) (bool, error) {
	pattern, err := sitepack.ParsePath(address)
	path, built := "", false
	if err == nil {
		path, built = pattern.Build(r.parameters)
	}
	if !built {
		return false, fault.New(fault.Internal, "", "the data route "+address+" cannot be built")
	}
	loaded, known, err := pageData(ctx, r.found.owner, path, r.customer)
	r.values["data"], r.live = loaded, true
	return known, err
}

func (r *rendering) loadRecord(ctx context.Context) (*rendered, bool, error) {
	exposure, err := r.exposed()
	if err != nil {
		return nil, false, err
	}
	source := &r.found.page.Source
	value := r.parameters[source.MatchField]
	record, err := draftRecord(ctx, exposure, r.preview.draftFor(source.Entity), map[string]any{source.MatchField: value}, r.translation)
	if err == nil && record == nil {
		record, err = publicRecord(ctx, exposure, source.MatchField, value, r.restriction(), r.translation)
	}
	if err != nil {
		return nil, false, err
	}
	if record == nil {
		moved, err := r.movedRecord(ctx, source, value)
		return moved, false, err
	}
	if id := textAt(record, "id"); id != "" {
		r.tags = append(r.tags, recordTag(source.Entity, id))
	}
	if err := r.show(ctx, exposure, record); err != nil {
		return nil, false, err
	}
	return nil, true, nil
}

func (r *rendering) movedRecord(ctx context.Context, source *site.Source, value string) (*rendered, error) {
	moved, err := movedValue(ctx, source.Entity, source.MatchField, value)
	if err != nil || moved == nil {
		return nil, err
	}
	location, built := r.found.pattern.Build(map[string]string{source.MatchField: *moved})
	if !built {
		return nil, nil
	}
	if segment, prefixed := r.parameters[site.PrefixParameter]; prefixed {
		location = "/" + segment + location
	}
	return &rendered{location: r.prefix() + location}, nil
}

func (r *rendering) show(ctx context.Context, exposure *site.Exposure, record object) error {
	if err := attachImages(ctx, exposure, []object{record}); err != nil {
		return err
	}
	tags, err := annotateTerms(ctx, exposure, []object{record})
	if err != nil {
		return err
	}
	r.tags = append(r.tags, tags...)
	if r.found.page.Source.Kind == site.Record && exposure.Exposes(publishedAt) && textAt(record, publishedAt) != "" {
		if err := r.loadAdjacent(ctx, exposure, record); err != nil {
			return err
		}
	}
	if prefix := r.found.prefix; prefix != nil {
		if segment, present := prefix.record[r.found.page.Prefix.Field]; present {
			record[sitePrefix] = segment
		}
	}
	r.annotateAddresses(exposure.Entity, []object{record}, r.prefix())
	if record["url"] == nil {
		record["url"] = r.prefix() + r.path
	}
	r.values["record"] = record
	return nil
}

func (r *rendering) loadAdjacent(ctx context.Context, exposure *site.Exposure, record object) error {
	r.tags = append(r.tags, entityTag(exposure.Entity))
	adjacent := object{}
	for _, key := range []string{"previous", "next"} {
		found, err := neighbour(ctx, exposure, record, key == "previous", r.restriction(), r.translation)
		if err != nil {
			return err
		}
		if found == nil {
			continue
		}
		if err := r.annotatePrefixes(ctx, exposure.Entity, []object{found}); err != nil {
			return err
		}
		path, title := r.recordPath(exposure.Entity, found), firstText(found, "title", "name")
		if path != "" && title != "" {
			adjacent[key] = object{"title": title, "url": r.prefix() + path}
		}
	}
	r.values["adjacent"] = adjacent
	return nil
}

func (r *rendering) loadSingle(ctx context.Context) (*rendered, bool, error) {
	exposure, err := r.exposed()
	if err != nil {
		return nil, false, err
	}
	source := &r.found.page.Source
	r.tags = append(r.tags, entityTag(source.Entity))
	record, err := draftRecord(ctx, exposure, r.preview.draftFor(source.Entity), source.Conditions, r.translation)
	if err == nil && record == nil {
		record, err = singleRecord(ctx, exposure, source.Conditions, r.translation)
	}
	if err != nil || record == nil {
		return nil, false, err
	}
	if err := r.show(ctx, exposure, record); err != nil {
		return nil, false, err
	}
	return nil, true, nil
}

func (r *rendering) loadList(ctx context.Context) (*rendered, bool, error) {
	exposure, err := r.exposed()
	if err != nil {
		return nil, false, err
	}
	var term object
	filters := r.restriction().filters()
	if wanted := r.found.page.Term; wanted != nil {
		found, err := findTerm(ctx, wanted, r.parameters[site.TermParameter])
		if err != nil || found == nil {
			return nil, false, err
		}
		term = shownTerm(found.term)
		r.tags, r.values["term"] = append(r.tags, termTags()...), term
		filters = append([]query.Filter{anyOf(wanted.Field, found.ids)}, filters...)
	}
	if err := r.chooseTemplate(ctx, term); err != nil {
		return nil, false, err
	}
	source := &r.found.page.Source
	size := source.PerPage
	if limit, set := inheritedLimit(at(r.listing, "blocks")); set {
		size = limit
	}
	size = min(max(size, 1), site.MostPerPage)
	current := requestedPage(r.query)
	records, total, err := (&listing{
		exposure: exposure, filters: filters, sort: filledRaw(source.Sort), offset: (current - 1) * size, limit: size, translation: r.translation,
	}).run(ctx)
	if err != nil {
		return nil, false, err
	}
	if look := r.preview.chosenLook(); look != nil && look.empty {
		records, total = nil, 0
	}
	pages := max((total+size-1)/size, 1)
	if current > pages {
		return nil, false, nil
	}
	return nil, true, r.showList(ctx, exposure, records, object{"page": current, "pages": pages, "total": total})
}

func (r *rendering) showList(ctx context.Context, exposure *site.Exposure, records []object, pagination object) error {
	r.tags = append(r.tags, entityTag(exposure.Entity))
	if err := attachImages(ctx, exposure, records); err != nil {
		return err
	}
	if err := r.annotatePrefixes(ctx, exposure.Entity, records); err != nil {
		return err
	}
	tags, err := annotateTerms(ctx, exposure, records)
	if err != nil {
		return err
	}
	r.tags = append(r.tags, tags...)
	r.annotateAddresses(exposure.Entity, records, r.prefix())
	shown := make([]any, len(records))
	for index, record := range records {
		shown[index] = record
	}
	r.values["records"] = shown
	vocabularies, err := r.vocabularies(ctx, exposure.Entity)
	if err != nil {
		return err
	}
	if len(vocabularies) > 0 {
		r.tags, r.values["vocabularies"] = append(r.tags, termTags()...), vocabularies
	}
	base, current := r.prefix()+strings.TrimRight(r.path, "/"), pagination["page"].(int)
	link := func(number int, exists bool) any {
		switch {
		case !exists:
			return nil
		case number == 1:
			return base
		}
		return fmt.Sprintf("%s?page=%d", base, number)
	}
	pagination["previous_url"] = link(current-1, current > 1)
	pagination["next_url"] = link(current+1, current < pagination["pages"].(int))
	r.values["pagination"] = pagination
	return nil
}

func unrenderable(err error) error {
	chain := []string{err.Error()}
	for cause := errors.Unwrap(err); cause != nil; cause = errors.Unwrap(cause) {
		chain = append(chain, cause.Error())
	}
	return fault.New(fault.Internal, "", "template error: "+strings.Join(chain, "; "))
}

func (r *rendering) written(ctx context.Context, expression *string) (*string, error) {
	if expression == nil {
		return nil, nil
	}
	template, err := r.environment.TemplateFromString(*expression)
	if err != nil {
		return nil, unrenderable(err)
	}
	text, err := template.RenderCtx(ctx, r.values)
	if err != nil {
		return nil, unrenderable(err)
	}
	return &text, nil
}

func orNothing(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func (r *rendering) finish(ctx context.Context) (*rendered, error) {
	parameters := object{}
	for name, value := range r.parameters {
		parameters[name] = value
	}
	page := object{"owner": r.found.owner, "key": r.found.page.Key, "path": r.path, "params": parameters}
	r.values["page"] = page
	if err := r.describe(ctx, page); err != nil {
		return nil, err
	}
	record, _ := r.values["record"].(object)
	if err := r.chooseTemplate(ctx, record); err != nil {
		return nil, err
	}
	name := sitepack.TemplateName(r.found.owner, r.found.page.Template)
	if r.template != nil {
		r.values["__design"], name = r.template, site.PageTemplate
	}
	template, err := r.environment.GetTemplate(name)
	if err != nil {
		return nil, unrenderable(err)
	}
	html, err := template.RenderCtx(ctx, r.values)
	if err != nil {
		return nil, unrenderable(err)
	}
	filled := (&filler{runtime: r.siteRuntime, site: r.values["site"].(object), translation: r.translation}).fill(ctx, html)
	return &rendered{html: filled.html, tags: slices.Concat(r.tags, []string{entityTag(site.DesignEntity)}, filled.tags), live: r.live || filled.live}, nil
}
