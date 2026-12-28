package site

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/contracts/site"
	"aphel/module"
	"aphel/query"
	"aphel/record"
)

const (
	shortestQuery    = 2
	longestQuery     = 100
	resultsPerSource = 10
	mostResults      = 30
)

var searchable = []string{"title", "name", "summary", "description", "seo_description"}

func searchPath(locale string) string {
	if strings.HasPrefix(locale, "pt") {
		return site.SearchPaths[0]
	}
	return site.SearchPaths[1]
}

func isSearch(path string) bool {
	return slices.Contains(site.SearchPaths, strings.TrimRight(path, "/"))
}

func firstValue(query, name string) (string, bool) {
	for pair := range strings.SplitSeq(query, "&") {
		key, value, _ := strings.Cut(pair, "=")
		if unescaped(key) == name {
			return unescaped(value), true
		}
	}
	return "", false
}

func unescaped(written string) string {
	if decoded, err := url.QueryUnescape(written); err == nil {
		return strings.ToValidUTF8(decoded, "\uFFFD")
	}
	return written
}

func requestedSearch(query string) string {
	written, _ := firstValue(query, "q")
	letters := []rune(strings.TrimSpace(written))
	return string(letters[:min(len(letters), longestQuery)])
}

func searchFilter(exposure *site.Exposure, entity *record.Entity, words, translation string) *query.Filter {
	var conditions []query.Filter
	for _, field := range searchable {
		if !slices.Contains(exposure.Fields, field) {
			continue
		}
		conditions = append(conditions, *query.Where(field, query.Contains, words))
		if key := field + site.TranslationsSuffix; translation != "" && entity != nil && entity.Field(key) != nil {
			conditions = append(conditions, *query.Where(key, query.Contains, words))
		}
	}
	if len(conditions) == 0 {
		return nil
	}
	return query.Or(conditions...)
}

func (s *siteRuntime) search(ctx context.Context, words, prefix, translation string) ([]any, error) {
	results := []any{}
	if utf8.RuneCountInString(words) < shortestQuery {
		return results, nil
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for index := range s.exposures {
		exposure := s.exposures[index].Exposure
		if seen[exposure.Entity] {
			continue
		}
		seen[exposure.Entity] = true
		entity, err := registry.Require(exposure.Entity)
		if err != nil {
			entity = nil
		}
		filter := searchFilter(exposure, entity, words, translation)
		if filter == nil {
			continue
		}
		found, _, err := (&listing{exposure: exposure, filters: []query.Filter{*filter}, limit: resultsPerSource, translation: translation}).run(ctx)
		if err != nil {
			return nil, err
		}
		if err := s.annotatePrefixes(ctx, exposure.Entity, found); err != nil {
			return nil, err
		}
		if err := attachImages(ctx, exposure, found); err != nil {
			return nil, err
		}
		results = append(results, s.searchResults(exposure, entity, found, prefix)...)
		if len(results) >= mostResults {
			break
		}
	}
	return results[:min(len(results), mostResults)], nil
}

func (s *siteRuntime) searchResults(exposure *site.Exposure, entity *record.Entity, found []object, prefix string) (results []any) {
	var kind any
	if entity != nil && entity.Custom != nil {
		kind = entity.Custom.Singular
	}
	for _, one := range found {
		path, title := s.recordPath(exposure.Entity, one), firstText(one, "title", "name")
		if path == "" || title == "" {
			continue
		}
		var summary, picture any
		if text := firstText(one, "seo_description", "summary", "description"); text != "" {
			summary = text
		}
		for _, field := range exposure.Fields {
			if image, present := one[field+"_image"].(object); present {
				picture = image
				break
			}
		}
		results = append(results, object{
			"title": title, "summary": summary, "url": prefix + path, "published_at": one[publishedAt], "kind": kind, "image": picture,
		})
	}
	return results
}
