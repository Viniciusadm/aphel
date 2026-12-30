package exports

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/contracts/exports"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/sheet"
)

func encode(format exports.Format, columns []column, lines [][]sheet.Cell) ([]byte, error) {
	headers := make([]string, len(columns))
	for index := range columns {
		headers[index] = columns[index].label
	}
	if format == exports.CSV {
		return sheet.CSV(headers, lines, ','), nil
	}
	return sheet.XLSX(headers, lines)
}

func collect(ctx context.Context, set *fields.Set, asked *exports.Query, columns []column) ([][]sheet.Cell, error) {
	zone, err := query.Zone(ctx)
	if err != nil {
		return nil, err
	}
	ids, total, err := query.List(ctx, set.Entity, search(asked, mostRows+1))
	if err != nil {
		return nil, err
	}
	if total > mostRows || len(ids) > mostRows {
		return nil, fault.Newf(fault.Validation, codeTooLarge, "exports are limited to %d records", mostRows)
	}
	lines := make([][]sheet.Cell, 0, len(ids))
	for chunk := range slices.Chunk(ids, rowsAtOnce) {
		found, err := valuesOf(ctx, set, columns, chunk)
		if err != nil {
			return nil, err
		}
		named, err := labelsOf(ctx, columns, found)
		if err != nil {
			return nil, err
		}
		for _, id := range chunk {
			values, exists := found[id]
			if !exists {
				continue
			}
			line := make([]sheet.Cell, len(columns))
			for index := range columns {
				line[index] = columns[index].cell(id, values, named, zone)
			}
			lines = append(lines, line)
		}
	}
	return lines, nil
}

func labelsOf(ctx context.Context, columns []column, rows map[string]record.Values) (*labels, error) {
	named := &labels{known: map[string]map[string]string{}}
	for kind, ids := range referencesOf(columns, rows) {
		read := relatedTitles
		switch kind {
		case userLabels:
			read = emails
		case teamLabels:
			read = teamNames
		}
		known, err := read(ctx, kind, ids)
		if err != nil {
			return nil, err
		}
		named.known[kind] = known
	}
	return named, nil
}

func relatedTitles(ctx context.Context, kind string, ids []string) (map[string]string, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	entity := registry.Find(kind)
	if entity == nil || !scope.Has(entity.Read) {
		return nil, nil
	}
	set, err := fields.Visible(ctx, entity)
	if err != nil || set.Active(entity.Title) == nil {
		return nil, err
	}
	readable, err := query.Allowed(ctx, entity, entity.Read, ids)
	if err != nil || len(readable) == 0 {
		return nil, err
	}
	return records.Titles(ctx, entity, readable)
}
