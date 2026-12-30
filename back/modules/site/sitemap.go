package site

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"aphel/contracts/site"
)

const (
	mostAddresses = 50_000
	addressBatch  = 500
)

type address struct {
	location   string
	modified   string
	alternates [][2]string
	languages  []string
	everywhere bool
}

type sitemapper struct {
	*siteRuntime
	addresses []address
	tags      []string
}

func dayOf(record object) string {
	letters := []rune(textAt(record, "updated_at"))
	if day := string(letters[:min(len(letters), 10)]); len(day) == 10 {
		return day
	}
	return ""
}

func valueText(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case json.Number:
		return value.String()
	}
	return ""
}

func joined(base, path string) string {
	if base == "" {
		return path
	}
	return base + strings.TrimRight(path, "/")
}

func (m *sitemapper) add(location, modified string) {
	m.addresses = append(m.addresses, address{location: location, modified: modified, everywhere: true})
}

func (m *sitemapper) records(ctx context.Context, known *route, within *restriction, base string) error {
	source := known.page.Source
	exposure := m.exposure(known.owner, source.Entity)
	if exposure == nil {
		return nil
	}
	m.tags = append(m.tags, entityTag(source.Entity))
	for page := 0; ; page++ {
		found, total, err := (&listing{exposure: exposure, filters: within.filters(), sort: "id", offset: page * addressBatch, limit: addressBatch}).run(ctx)
		if err != nil {
			return err
		}
		for _, record := range found {
			value := valueText(record[source.MatchField])
			if path, built := known.pattern.Build(map[string]string{source.MatchField: value}); value != "" && built {
				m.addresses = append(m.addresses, address{location: joined(base, path), modified: dayOf(record), languages: translatedLanguages(exposure, record)})
			}
		}
		if len(found) < addressBatch || (page+1)*addressBatch >= total || len(m.addresses) >= mostAddresses {
			return nil
		}
	}
}

func (m *sitemapper) parameters(ctx context.Context, known *route) ([]map[string]string, error) {
	if known.page.Term == nil {
		return []map[string]string{nil}, nil
	}
	m.tags = append(m.tags, termTags()...)
	slugs, err := termSlugs(ctx, known.page.Term)
	found := make([]map[string]string, len(slugs))
	for index, slug := range slugs {
		found[index] = map[string]string{site.TermParameter: slug}
	}
	return found, err
}

func (m *sitemapper) route(ctx context.Context, known *route) error {
	source := known.page.Source
	switch source.Kind {
	case site.Static:
		if path, built := known.pattern.Build(nil); built {
			m.add(path, "")
		}
	case site.Single:
		exposure := m.exposure(known.owner, source.Entity)
		if exposure == nil {
			return nil
		}
		m.tags = append(m.tags, entityTag(source.Entity))
		record, err := singleRecord(ctx, exposure, source.Conditions, "")
		if err != nil {
			return err
		}
		if path, built := known.pattern.Build(nil); record != nil && built {
			m.add(path, dayOf(record))
		}
	case site.List:
		m.tags = append(m.tags, entityTag(source.Entity))
		all, err := m.parameters(ctx, known)
		if err != nil {
			return err
		}
		for _, parameters := range all {
			if path, built := known.pattern.Build(parameters); built {
				m.add(path, "")
			}
		}
	case site.Record:
		return m.records(ctx, known, nil, "")
	}
	return nil
}

func (m *sitemapper) underPrefix(ctx context.Context, known *route) error {
	prefix := known.page.Prefix
	m.tags = append(m.tags, entityTag(prefix.Entity))
	candidates, err := m.candidates(ctx, known)
	if err != nil {
		return err
	}
	for _, candidate := range candidates {
		segment, id := valueText(candidate[prefix.Field]), textAt(candidate, "id")
		if len(m.addresses) >= mostAddresses {
			return nil
		}
		if segment == "" || id == "" {
			continue
		}
		if known.page.Source.Kind == site.Record {
			if err := m.records(ctx, known, &restriction{prefix.Scope, id}, "/"+segment); err != nil {
				return err
			}
			continue
		}
		all, err := m.parameters(ctx, known)
		if err != nil {
			return err
		}
		for _, parameters := range all {
			if path, built := known.pattern.Build(parameters); built {
				m.add(joined("/"+segment, path), dayOf(candidate))
			}
		}
	}
	return nil
}

func (s *siteRuntime) addresses(ctx context.Context) ([]address, []string, error) {
	collector := &sitemapper{siteRuntime: s}
	for _, known := range s.everyRoute() {
		if known.page.SEO.NoIndex || known.page.NeedsCustomer() || len(collector.addresses) >= mostAddresses {
			continue
		}
		collect := collector.route
		if known.page.Prefix != nil {
			collect = collector.underPrefix
		}
		if err := collect(ctx, known); err != nil {
			return nil, nil, err
		}
	}
	return collector.addresses[:min(len(collector.addresses), mostAddresses)], collector.tags, nil
}

func (s *siteRuntime) homeTarget(ctx context.Context, settings *SiteSettings, translation string) (*resolvedTarget, error) {
	if settings.Home == nil {
		return nil, nil
	}
	wanted := parseTarget(*settings.Home)
	if wanted == nil {
		return nil, nil
	}
	return s.resolve(ctx, wanted, translation)
}

func (s *siteRuntime) serves(ctx context.Context, path string) (bool, error) {
	if strings.TrimRight(path, "/") == "" {
		_, settings, err := settingsOf(ctx)
		if err != nil {
			return false, err
		}
		if home, err := s.homeTarget(ctx, settings, ""); err == nil && home != nil {
			return true, nil
		}
	}
	found, _, err := s.addresses(ctx)
	return slices.ContainsFunc(found, func(one address) bool { return strings.TrimRight(one.location, "/") == strings.TrimRight(path, "/") }), err
}

func (a *address) offeredIn(language, usual string) bool {
	return language == usual || a.everywhere || slices.Contains(a.languages, language)
}

func (a *address) in(bases [][2]string, base [2]string) *address {
	usual := bases[0][0]
	if !a.offeredIn(base[0], usual) {
		return nil
	}
	shown := &address{location: base[1] + a.location, modified: a.modified}
	for _, other := range bases {
		if a.offeredIn(other[0], usual) {
			shown.alternates = append(shown.alternates, [2]string{other[0], other[1] + a.location})
		}
	}
	if len(shown.alternates) > 1 {
		shown.alternates = append(shown.alternates, [2]string{"x-default", bases[0][1] + a.location})
	} else {
		shown.alternates = nil
	}
	return shown
}

func sitemapXML(found []address, bases [][2]string) string {
	escape := func(text string) string { return strings.ReplaceAll(escapeLetter(text), "'", "&apos;") }
	var xml strings.Builder
	xml.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<urlset xmlns=\"http://www.sitemaps.org/schemas/sitemap/0.9\" xmlns:xhtml=\"http://www.w3.org/1999/xhtml\">\n")
	written := 0
	for _, base := range bases {
		for index := range found {
			shown := found[index].in(bases, base)
			if shown == nil || written >= mostAddresses {
				continue
			}
			written++
			xml.WriteString("  <url><loc>" + escape(shown.location) + "</loc>")
			if shown.modified != "" {
				xml.WriteString("<lastmod>" + escape(shown.modified) + "</lastmod>")
			}
			for _, alternate := range shown.alternates {
				xml.WriteString(`<xhtml:link rel="alternate" hreflang="` + escape(alternate[0]) + `" href="` + escape(alternate[1]) + `"/>`)
			}
			xml.WriteString("</url>\n")
		}
	}
	xml.WriteString("</urlset>\n")
	return xml.String()
}
