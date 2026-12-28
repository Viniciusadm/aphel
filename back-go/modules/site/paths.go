package site

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"aphel/contracts/site"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/sitepack"
)

var fixedSegments = []string{"sitemap.xml", "robots.txt", "_aphel", "api"}

type claim struct{ entity, field string }

func shapeOf(path string) string {
	pattern, err := sitepack.ParsePath(path)
	if err != nil {
		return ""
	}
	return pattern.Shape()
}

func claimsOf(bundles []site.Bundle) (segments, prefixed []claim, literals []string) {
	for _, bundle := range bundles {
		for _, page := range bundle.Pages {
			if page.Prefix != nil {
				prefixed = append(prefixed, claim{page.Prefix.Entity, page.Prefix.Field})
				continue
			}
			shape := shapeOf(page.Path)
			if page.Source.Kind == site.Record && shape == "/{}" {
				segments = append(segments, claim{page.Source.Entity, page.Source.MatchField})
			}
			if first, _ := firstSegment(shape); first != "" && first != "{}" {
				literals = append(literals, first)
			}
		}
	}
	return segments, prefixed, literals
}

func reservedSegment(value string) bool {
	return slices.Contains(fixedSegments, value) || slices.Contains(site.ReservedPrefixes, "/"+value)
}

func (c claim) valueIn(write *record.Write) string {
	if c.entity != write.Entity.Type {
		return ""
	}
	value, _ := write.Values[c.field].(string)
	return strings.TrimSpace(value)
}

func (c claim) usedBy(ctx context.Context, value, except string) (bool, error) {
	entity, known, err := module.EnabledEntity(ctx, c.entity)
	if err != nil || !known {
		return false, err
	}
	ids, _, err := query.List(asSystem(ctx), entity, &query.Query{
		Filter:   query.And(*query.Where(c.field, query.Eq, value), *query.Where("id", query.Neq, except)),
		Archived: "include", Limit: 2,
	})
	return len(ids) > 0, err
}

func pathTaken(field string) error {
	return coded("site_path_taken", "this address is already used on the site", field, "is already used by another page of the site")
}

func guardPaths(ctx context.Context, tx *database.Tx, write *record.Write) error {
	bundles, err := bundled(ctx)
	if err != nil {
		slog.WarnContext(ctx, "site pages unavailable; addresses are not checked", "error", err)
		return nil
	}
	segments, prefixed, literals := claimsOf(bundles)
	claimed := func(one claim) bool { return one.valueIn(write) != "" }
	if !slices.ContainsFunc(prefixed, claimed) && !slices.ContainsFunc(segments, claimed) {
		return nil
	}
	if err := lockPaths(ctx, tx); err != nil {
		return err
	}
	check := func(own, others []claim, refused func(string) bool) error {
		for _, one := range own {
			value := one.valueIn(write)
			if value == "" {
				continue
			}
			if refused(value) {
				return pathTaken(one.field)
			}
			for _, other := range others {
				used, err := other.usedBy(ctx, value, write.Record.ID)
				if err != nil {
					return err
				}
				if used {
					return pathTaken(one.field)
				}
			}
		}
		return nil
	}
	err = check(prefixed, segments, func(value string) bool { return slices.Contains(literals, value) || reservedSegment(value) })
	if err != nil {
		return err
	}
	return check(segments, prefixed, func(string) bool { return false })
}

func checkDesign(_ context.Context, _ *database.Tx, write *record.Write) error {
	target, _ := write.Values["target"].(string)
	kind, _ := write.Values["kind"].(string)
	prefix, key, whole := strings.Cut(target, ":")
	if !whole || prefix != kind || key == "" || len(key) > 120 {
		return fault.New(fault.Validation, codeDesign, "the design target must be <kind>:<key>")
	}
	draft, present := write.Values["draft_content"]
	if !present {
		return nil
	}
	text, _ := draft.(string)
	_, err := checkedDesign(kind, text)
	return err
}
