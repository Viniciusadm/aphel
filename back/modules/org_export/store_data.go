package org_export

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
	"aphel/tenant"
)

const pageSize = 1000

var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

type column struct {
	name      string
	kind      string
	nullable  bool
	generated bool
}

type shape struct {
	name       string
	columns    []column
	primary    []string
	references []string
	unique     map[string][]string
}

type schema struct{ tables map[string]*shape }

type selection struct {
	table       string
	partition   *record.Partition
	attached    bool
	recordTypes []string
}

func loadSchema(ctx context.Context) (*schema, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	known := &schema{tables: map[string]*shape{}}
	_, err = database.All(ctx, db, func(row database.Row) (found column, err error) {
		var table, extra string
		if err := row.Scan(&table, &found.name, &found.nullable, &found.kind, &extra); err != nil {
			return found, err
		}
		found.generated = strings.Contains(extra, "virtual generated") || strings.Contains(extra, "stored generated")
		if !identifier.MatchString(table) || !identifier.MatchString(found.name) {
			return found, nil
		}
		if known.tables[table] == nil {
			known.tables[table] = &shape{name: table}
		}
		known.tables[table].columns = append(known.tables[table].columns, found)
		return found, nil
	}, "SELECT table_name, column_name, is_nullable = 'YES', LOWER(data_type), LOWER(extra) FROM information_schema.columns WHERE table_schema = DATABASE() ORDER BY table_name, ordinal_position")
	if err != nil {
		return nil, err
	}
	_, err = database.All(ctx, db, func(row database.Row) (none struct{}, err error) {
		var table, name string
		var primary bool
		if err := row.Scan(&table, &name, &primary); err != nil || known.tables[table] == nil {
			return none, err
		}
		if one := known.tables[table]; primary {
			one.primary = append(one.primary, name)
		} else {
			one.references = append(one.references, name)
		}
		return none, nil
	}, "SELECT table_name, column_name, constraint_name = 'PRIMARY' FROM information_schema.key_column_usage "+
		"WHERE table_schema = DATABASE() AND (constraint_name = 'PRIMARY' OR referenced_table_name = table_name) ORDER BY table_name, ordinal_position")
	if err != nil {
		return nil, err
	}
	_, err = database.All(ctx, db, func(row database.Row) (none struct{}, err error) {
		var table, index string
		var name *string
		if err := row.Scan(&table, &index, &name); err != nil || known.tables[table] == nil {
			return none, err
		}
		one := known.tables[table]
		if one.unique == nil {
			one.unique = map[string][]string{}
		}
		if name == nil {
			name = new("")
		}
		one.unique[index] = append(one.unique[index], *name)
		return none, nil
	}, "SELECT table_name, index_name, column_name FROM information_schema.statistics "+
		"WHERE table_schema = DATABASE() AND non_unique = 0 AND index_name <> 'PRIMARY' ORDER BY table_name, index_name, seq_in_index")
	return known, err
}

func (s *schema) require(table string) (*shape, error) {
	if s.tables[table] == nil {
		return nil, fault.Newf(fault.Internal, "", "table %s does not exist", table)
	}
	return s.tables[table], nil
}

func (s *shape) column(name string) *column {
	at := slices.IndexFunc(s.columns, func(known column) bool { return known.name == name })
	if at < 0 {
		return nil
	}
	return &s.columns[at]
}

func (c *column) expression() string {
	name := database.Column("r", c.name)
	switch c.kind {
	case "datetime", "timestamp":
		return "DATE_FORMAT(" + name + ", '%Y-%m-%dT%H:%i:%s.%fZ')"
	case "date":
		return "DATE_FORMAT(" + name + ", '%Y-%m-%d')"
	case "decimal":
		return "CAST(" + name + " AS CHAR)"
	}
	return name
}

func (s *shape) statement(wanted *selection, offset int) *database.Statement {
	pairs, order := make([]string, len(s.columns)), []string{}
	for index := range s.columns {
		pairs[index] = "'" + s.columns[index].name + "', " + s.columns[index].expression()
		if len(s.primary) == 0 {
			order = append(order, database.Column("r", s.columns[index].name))
		}
	}
	for _, name := range s.primary {
		order = append(order, database.Column("r", name))
	}
	statement := database.NewStatement("SELECT JSON_OBJECT(" + strings.Join(pairs, ", ") + ") FROM " + database.Quote(s.name) + " r WHERE 1 = 1")
	if wanted.partition != nil {
		statement.Add(" AND "+database.Column("r", wanted.partition.Column)+" = ?", wanted.partition.Value)
	}
	if wanted.attached {
		statement.Add(" AND r.id IN (SELECT a.file_id FROM attachments a)")
	}
	if wanted.recordTypes != nil {
		statement.Add(" AND r.record_type IN ").AddList(wanted.recordTypes)
	}
	return statement.Add(" ORDER BY "+strings.Join(order, ", ")+" LIMIT ? OFFSET ?", pageSize, offset)
}

func (s *schema) each(ctx context.Context, wanted selection, visit func([]row) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	known, err := s.require(wanted.table)
	if err != nil {
		return err
	}
	for offset := 0; ; offset += pageSize {
		page, err := database.Select(ctx, db, func(stored database.Row) (found row, err error) {
			var content []byte
			if err := stored.Scan(&content); err != nil {
				return nil, err
			}
			return found, decode(strings.NewReader(string(content)), &found)
		}, known.statement(&wanted, offset))
		if err != nil {
			return err
		}
		if err := visit(page); err != nil || len(page) < pageSize {
			return err
		}
	}
}

func organizationProfile(ctx context.Context) (*profile, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, func(row database.Row) (found profile, err error) {
		return found, row.Scan(&found.Name, &found.Locale, &found.Timezone, &found.Currency)
	}, "SELECT name, locale, timezone, currency FROM organization_settings WHERE id = 1")
	if err == nil && found == nil {
		err = fault.New(fault.NotFound, "", "organization was not found")
	}
	return found, err
}

func members(ctx context.Context) ([]member, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found member, err error) {
		var roles []byte
		if err := row.Scan(&found.ID, &found.Email, &found.Name, &found.Role, &found.Status, &found.Password, &found.Locale, &roles); err != nil || roles == nil {
			return found, err
		}
		return found, payload.Decode(roles, &found.Roles)
	}, "SELECT u.id, u.email, u.display_name, r.`key`, u.status, u.password_hash, u.locale, "+
		"(SELECT JSON_ARRAYAGG(a.`key`) FROM user_additional_roles ar JOIN roles a ON a.id = ar.role_id WHERE ar.user_id = u.id) "+
		"FROM users u JOIN roles r ON r.id = u.role_id ORDER BY u.email")
}

func configKeys(ctx context.Context) (map[configKind]map[string]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	_, keyed, err := module.Provider[configuration.Keys](ctx)
	if err != nil {
		return nil, err
	}
	found := map[configKind]map[string]string{}
	for _, source := range configSources {
		found[source.kind] = map[string]string{}
		if !keyed {
			continue
		}
		if found[source.kind], err = configuration.StoredReferenceKeys(ctx, source.reference); err != nil {
			return nil, err
		}
	}
	found[relationship], err = database.Pairs(ctx, db, "SELECT id, `key` FROM relationship_definitions")
	return found, err
}

func operator(ctx context.Context, email string) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	statement := database.NewStatement("SELECT u.id FROM users u JOIN roles r ON r.id = u.role_id WHERE u.status = 'active' AND r.`key` = 'admin' ORDER BY u.created_at, u.id LIMIT 1")
	refusal := "the installation has no active administrator"
	if email != "" {
		statement = database.NewStatement("SELECT id FROM users WHERE status = 'active' AND LOWER(email) = ?", strings.ToLower(strings.TrimSpace(email)))
		refusal = email + " is not an active user"
	}
	found, err := database.SelectFirst(ctx, db, database.Value[string], statement)
	if err != nil {
		return "", err
	}
	if found == nil {
		return "", fault.New(fault.Configuration, "", refusal)
	}
	return *found, nil
}

func (c *column) bound(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	text, written := value.(string)
	switch {
	case c.kind == "json":
		return database.JSON(value)
	case written && (c.kind == "datetime" || c.kind == "timestamp"):
		return strings.Replace(strings.TrimSuffix(strings.TrimSuffix(text, "Z"), "+00:00"), "T", " ", 1), nil
	case written:
		return text, nil
	}
	switch value := value.(type) {
	case bool:
		return value, nil
	case json.Number:
		return value.String(), nil
	}
	return database.JSON(value)
}
