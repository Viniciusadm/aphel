package org_export

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"aphel/record"
)

const teamsTable = "teams"

type distinction []string

func (i distinction) of(line row) string {
	parts := make([]string, len(i))
	for index, name := range i {
		if line[name] == nil {
			return ""
		}
		parts[index] = strings.ToLower(strings.TrimSpace(fmt.Sprint(line[name])))
	}
	return strings.Join(parts, "\x00")
}

func (s *shape) identities(name string) []distinction {
	var found []distinction
	for _, index := range slices.Sorted(maps.Keys(s.unique)) {
		if !slices.Contains(s.unique[index], "") {
			found = append(found, s.unique[index])
		}
	}
	if s.column(name) != nil {
		found = append(found, distinction{name})
	}
	return found
}

type occupants []map[string][]string

func occupy(identities []distinction, present []row) occupants {
	found := make(occupants, len(identities))
	for index, one := range identities {
		found[index] = map[string][]string{}
		for _, line := range present {
			if key := one.of(line); key != "" {
				id, _ := line["id"].(string)
				found[index][key] = append(found[index][key], id)
			}
		}
	}
	return found
}

func (o occupants) claim(identities []distinction, line row, taken map[string]bool) string {
	for index, one := range identities {
		for _, id := range o[index][one.of(line)] {
			if !taken[id] {
				taken[id] = true
				return id
			}
		}
	}
	return ""
}

func (r *restoring) reuse(ctx context.Context, entities []*record.Entity, sets []*dataset) error {
	for _, known := range sets {
		name := ""
		if known.table == teamsTable {
			name = "name"
		}
		if err := r.reuseTable(ctx, known.table, name, known.path(), func(line row) row { return line }); err != nil {
			return err
		}
	}
	for _, entity := range entities {
		if entity.Partition != nil || slices.ContainsFunc(configSources, func(source configSource) bool { return source.table == entity.Table }) {
			continue
		}
		if err := r.reuseTable(ctx, entity.Table, entity.Title, recordPath(entity.Type), func(line row) row {
			content, _ := line["row"].(map[string]any)
			return content
		}); err != nil {
			return err
		}
	}
	return nil
}

func (r *restoring) reuseTable(ctx context.Context, name, title, path string, content func(row) row) error {
	table, err := r.require(name)
	if err != nil {
		return err
	}
	identities := table.identities(title)
	if len(identities) == 0 || table.column("id") == nil {
		return nil
	}
	var present []row
	if err := r.schema.each(ctx, selection{table: name}, func(page []row) error {
		present = append(present, page...)
		return nil
	}); err != nil || len(present) == 0 {
		return err
	}
	occupied, taken, silent := occupy(identities, present), map[string]bool{}, r.quiet()
	return r.rows(path, func(line row) error {
		mapped := silent.row(table, content(line))
		archived, _ := mapped["id"].(string)
		if archived == "" {
			return nil
		}
		if id := occupied.claim(identities, mapped, taken); id != "" {
			r.moved[archived] = id
		}
		return nil
	})
}
