package fields

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/clock"
	"aphel/database"
	"aphel/field"
	"aphel/record"
)

const (
	managedPosition = 10_000
	seedBatch       = 100

	keepSystem  = "IF(field_definitions.is_system, new.%[1]s, field_definitions.%[1]s)"
	keepManaged = "IF(field_definitions.module_key <=> new.module_key, new.%[1]s, field_definitions.%[1]s)"
)

type seed struct {
	kind, key, label, stored       string
	column, module                 *string
	required, searchable, personal bool
	sensitive, system              bool
	position                       int
	config                         field.Config
	options                        []field.Choice
}

func systemSeeds(entity *record.Entity) []seed {
	seeds := make([]seed, len(entity.Fields))
	for position := range entity.Fields {
		known := &entity.Fields[position]
		column := known.StoredIn()
		seeds[position] = seed{
			kind: entity.Type, key: known.Key, label: known.Labels.Text(), stored: string(known.Type), column: &column, system: true,
			required: known.Required, searchable: known.Searchable, personal: known.Personal, sensitive: known.Sensitive,
			position: position, config: known.Config, options: known.Options,
		}
	}
	return seeds
}

func managedSeeds(entity *record.Entity) []seed {
	var seeds []seed
	for index := range entity.Contracted {
		spec := &entity.Contracted[index]
		seeds = append(seeds, seed{
			kind: entity.Type, key: spec.Key, label: spec.Labels.Text(), stored: string(spec.Type), module: &spec.Module,
			position: managedPosition + index, config: spec.Config, options: spec.Options,
		})
	}
	return seeds
}

func Seed(ctx context.Context, tx *database.Tx, entities []*record.Entity, modules []string) error {
	tx.AfterCommit(Changed)
	var system, managed []seed
	for _, entity := range entities {
		system, managed = append(system, systemSeeds(entity)...), append(managed, managedSeeds(entity)...)
	}
	if err := store(ctx, tx, system, []string{"field_type", "column_name", "is_required", "config"}, keepSystem); err != nil {
		return err
	}
	if err := release(ctx, tx, modules, managed); err != nil {
		return err
	}
	slices.SortStableFunc(managed, func(left, right seed) int { return cmp.Compare(*left.module, *right.module) })
	for _, owned := range owners(managed) {
		if err := store(ctx, tx, owned, []string{"label", "field_type", "config"}, keepManaged); err != nil {
			return err
		}
	}
	return nil
}

func owners(seeds []seed) [][]seed {
	var groups [][]seed
	start := 0
	for index := range seeds {
		if index+1 == len(seeds) || *seeds[index+1].module != *seeds[index].module {
			groups = append(groups, seeds[start:index+1])
			start = index + 1
		}
	}
	return groups
}

func store(ctx context.Context, tx *database.Tx, seeds []seed, renewed []string, keep string) error {
	updates := make([]string, len(renewed))
	for index, column := range renewed {
		updates[index] = column + " = " + fmt.Sprintf(keep, column)
	}
	for batch := range slices.Chunk(seeds, seedBatch) {
		s := database.NewStatement("INSERT INTO field_definitions (id, record_type, `key`, label, field_type, is_system, column_name, is_required, " +
			"is_unique, is_searchable, is_personal, is_sensitive, is_active, position, config, module_key) VALUES ")
		for index := range batch {
			known := &batch[index]
			config, err := database.JSON(known.config.JSON())
			if err != nil {
				return err
			}
			if index > 0 {
				s.Add(", ")
			}
			s.Add("(?, ?, ?, ?, ?, ?, ?, ?, FALSE, ?, ?, ?, TRUE, ?, ?, ?)", clock.NewID(), known.kind, known.key, known.label, known.stored,
				known.system, known.column, known.required, known.searchable, known.personal, known.sensitive, known.position, config, known.module)
		}
		if _, err := database.Run(ctx, tx, s.Add(" AS new ON DUPLICATE KEY UPDATE "+strings.Join(updates, ", "))); err != nil {
			return err
		}
		if err := storeOptions(ctx, tx, batch); err != nil {
			return err
		}
	}
	return nil
}

func storeOptions(ctx context.Context, tx *database.Tx, seeds []seed) error {
	choosing := map[[2]string]*seed{}
	wanted := database.NewStatement("SELECT id, record_type, `key` FROM field_definitions WHERE module_key <=> ? AND is_system = ? AND (record_type, `key`) IN (",
		seeds[0].module, seeds[0].system)
	for index := range seeds {
		if known := &seeds[index]; len(known.options) > 0 {
			if len(choosing) > 0 {
				wanted.Add(", ")
			}
			wanted.Add("(?, ?)", known.kind, known.key)
			choosing[[2]string{known.kind, known.key}] = known
		}
	}
	if len(choosing) == 0 {
		return nil
	}
	found, err := database.Select(ctx, tx, func(row database.Row) (place [3]string, err error) {
		err = row.Scan(&place[0], &place[1], &place[2])
		return place, err
	}, wanted.Add(")"))
	if err != nil || len(found) == 0 {
		return err
	}
	s := database.NewStatement("INSERT IGNORE INTO field_options (id, field_id, value, label, color, position, is_active) VALUES ")
	separator := ""
	for _, place := range found {
		for position, option := range choosing[[2]string{place[1], place[2]}].options {
			s.Add(separator+"(?, ?, ?, ?, ?, ?, TRUE)", clock.NewID(), place[0], option.Value, option.Labels.Text(), option.Color, position)
			separator = ", "
		}
	}
	_, err = database.Run(ctx, tx, s)
	return err
}

func release(ctx context.Context, tx *database.Tx, modules []string, declared []seed) error {
	if len(modules) == 0 {
		return nil
	}
	s := database.NewStatement("UPDATE field_definitions SET module_key = NULL WHERE module_key IN ").AddList(modules)
	if len(declared) > 0 {
		s.Add(" AND (record_type, `key`) NOT IN (")
		for index, known := range declared {
			if index > 0 {
				s.Add(", ")
			}
			s.Add("(?, ?)", known.kind, known.key)
		}
		s.Add(")")
	}
	_, err := database.Run(ctx, tx, s)
	return err
}
