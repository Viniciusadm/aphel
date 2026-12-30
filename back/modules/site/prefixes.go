package site

import (
	"context"
	"strings"

	"aphel/contracts/site"
	"aphel/modules/site/blocks"
)

const (
	mostPrefixes = 500
	sitePrefix   = "site_prefix"
)

type prefixMatch struct {
	entity, scope, id string
	record            object
}

func (p *prefixMatch) restriction() *restriction {
	if p == nil {
		return nil
	}
	return &restriction{p.scope, p.id}
}

type foundRoute struct {
	*route
	parameters map[string]string
	prefix     *prefixMatch
}

func (s *siteRuntime) candidates(ctx context.Context, known *route) ([]object, error) {
	prefix := known.page.Prefix
	key := "prefix|" + s.revision + "|" + known.owner + "|" + prefix.Entity
	if cached := cachedAt(ctx, key); cached != nil {
		items, _ := parsed(cached.html).([]any)
		found := make([]object, len(items))
		for index, item := range items {
			found[index], _ = item.(object)
		}
		return found, nil
	}
	exposure := s.exposure(known.owner, prefix.Entity)
	if exposure == nil {
		return nil, nil
	}
	found, err := matching(ctx, exposure, prefix.Conditions, "", mostPrefixes, "")
	if err != nil {
		return nil, err
	}
	written, err := blocks.Encode(found)
	if err != nil {
		return nil, err
	}
	keepPage(ctx, key, newPage(written, ""), []string{entityTag(prefix.Entity)}, entryLifetime)
	return found, nil
}

func (s *siteRuntime) annotatePrefixes(ctx context.Context, entity string, found []object) error {
	for _, known := range s.prefixed {
		if known.page.Source.Entity != entity {
			continue
		}
		candidates, err := s.candidates(ctx, known)
		if err != nil {
			return err
		}
		for _, record := range found {
			scope, scoped := record[known.page.Prefix.Scope].(string)
			for _, candidate := range candidates {
				if scoped && textAt(candidate, "id") == scope {
					if segment, present := candidate[known.page.Prefix.Field]; present {
						record[sitePrefix] = segment
					}
					break
				}
			}
		}
		return nil
	}
	return nil
}

func splitPath(path string) (segment, rest string) {
	trimmed := strings.TrimLeft(path, "/")
	segment, rest, _ = strings.Cut(trimmed, "/")
	return segment, "/" + rest
}

func (s *siteRuntime) movedPrefix(ctx context.Context, path string) (string, error) {
	segment, rest := splitPath(path)
	if segment == "" {
		return "", nil
	}
	for _, known := range s.prefixed {
		if _, matches := known.pattern.Match(rest); !matches {
			continue
		}
		target, err := movedValue(ctx, known.page.Prefix.Entity, known.page.Prefix.Field, segment)
		if err != nil {
			return "", err
		}
		if target != nil {
			return "/" + *target + strings.TrimRight(rest, "/"), nil
		}
	}
	return "", nil
}

func (s *siteRuntime) find(ctx context.Context, path string) (*foundRoute, error) {
	fixed, parameters := s.match(path)
	if fixed != nil && !strings.HasPrefix(fixed.pattern.Shape(), "/{}") {
		return &foundRoute{fixed, parameters, nil}, nil
	}
	segment, rest := splitPath(path)
	if segment != "" && len(s.prefixed) > 0 {
		syncPages(ctx)
		for _, known := range s.prefixed {
			matched, matches := known.pattern.Match(rest)
			if !matches {
				continue
			}
			candidates, err := s.candidates(ctx, known)
			if err != nil {
				return nil, err
			}
			for _, candidate := range candidates {
				if textAt(candidate, known.page.Prefix.Field) != segment {
					continue
				}
				matched[site.PrefixParameter] = segment
				return &foundRoute{known, matched, &prefixMatch{known.page.Prefix.Entity, known.page.Prefix.Scope, textAt(candidate, "id"), candidate}}, nil
			}
		}
	}
	if fixed == nil {
		return nil, nil
	}
	return &foundRoute{fixed, parameters, nil}, nil
}
