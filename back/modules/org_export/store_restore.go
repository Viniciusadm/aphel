package org_export

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/database"
	"aphel/tenant"
)

const (
	idsAtOnce  = 500
	mostTraced = 50_000

	modulesTable = "installed_modules"
)

var statuses = []string{"active", "invited", "deactivated"}

func (s *schema) occupied(ctx context.Context, tables []string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	statement, separator := database.NewStatement("SELECT "), ""
	for _, table := range tables {
		if s.tables[table] != nil {
			statement.Add(separator + "EXISTS(SELECT 1 FROM " + database.Quote(table) + ")")
			separator = " OR "
		}
	}
	found, err := database.SelectFirst(ctx, db, database.Value[bool], statement)
	return found != nil && *found, err
}

func (s *shape) taken(ctx context.Context, q database.Querier, ids []string) (int, error) {
	if s.column("id") == nil {
		return 0, nil
	}
	total := 0
	for chunk := range slices.Chunk(ids, idsAtOnce) {
		count, err := database.SelectFirst(ctx, q, database.Value[int],
			database.NewStatement("SELECT COUNT(*) FROM "+database.Quote(s.name)+" WHERE id IN ").AddList(chunk))
		if err != nil {
			return 0, err
		}
		total += *count
	}
	return total, nil
}

func membersByEmail(ctx context.Context) (map[string]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Pairs(ctx, db, "SELECT LOWER(email), id FROM users")
}

func (m *member) insert(ctx context.Context, tx *database.Tx, joined time.Time) error {
	status := m.Status
	if !slices.Contains(statuses, status) {
		status = "deactivated"
	}
	_, err := database.Exec(ctx, tx, "INSERT INTO users (id, email, password_hash, display_name, status, locale, role_id, joined_at, email_verified_at) "+
		"SELECT ?, ?, ?, ?, ?, ?, r.id, ?, IF(? = 'invited', NULL, ?) FROM roles r WHERE r.`key` = COALESCE((SELECT k.`key` FROM roles k WHERE k.`key` = ?), ?)",
		m.ID, strings.ToLower(strings.TrimSpace(m.Email)), m.Password, m.Name, status, m.Locale, joined, status, joined, m.Role, access.MemberRole)
	if err != nil || len(m.Roles) == 0 {
		return err
	}
	_, err = database.Run(ctx, tx, database.NewStatement("INSERT IGNORE INTO user_additional_roles (user_id, role_id) SELECT u.id, r.id FROM users u JOIN roles r "+
		"WHERE u.id = ? AND r.id <> u.role_id AND NOT (r.is_system = TRUE AND r.`key` = ?) AND r.`key` IN ", m.ID, access.AdminRole).AddList(m.Roles))
	return err
}

func (s *shape) insert(ctx context.Context, q database.Querier, line row, updates bool) error {
	names, marks, updated := []string{}, []string{}, []string{}
	var arguments []any
	for index := range s.columns {
		known := &s.columns[index]
		value, given := line[known.name]
		if known.generated || !given {
			continue
		}
		bound, err := known.bound(value)
		if err != nil {
			return err
		}
		mark, name := "?", database.Quote(known.name)
		if known.kind == "json" && bound != nil {
			mark = "CAST(? AS JSON)"
		}
		names, marks, updated, arguments = append(names, name), append(marks, mark), append(updated, name+" = VALUES("+name+")"), append(arguments, bound)
	}
	statement := "INSERT INTO " + database.Quote(s.name) + " (" + strings.Join(names, ", ") + ") VALUES (" + strings.Join(marks, ", ") + ")"
	if updates {
		statement += " ON DUPLICATE KEY UPDATE " + strings.Join(updated, ", ")
	}
	_, err := database.Exec(ctx, q, statement, arguments...)
	return err
}

func (d *deferred) link(ctx context.Context, tx *database.Tx) error {
	_, err := database.Exec(ctx, tx, "UPDATE "+database.Quote(d.table)+" SET "+database.Quote(d.column)+" = ? WHERE id = ?", d.value, d.id)
	return err
}

type snapshot struct {
	kept      map[string]map[string]bool
	untraced  []string
	modules   *shape
	installed []row
}

func (s *shape) ids(ctx context.Context, q database.Querier) ([]string, error) {
	return database.All(ctx, q, database.Value[string], "SELECT CAST(id AS CHAR) FROM "+database.Quote(s.name)+" LIMIT ?", mostTraced+1)
}

func (s *schema) capture(ctx context.Context) (*snapshot, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	bases, err := database.All(ctx, db, database.Value[string], "SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE' "+
		"AND table_name NOT IN ('_sqlx_migrations', 'installed_modules', 'module_migrations') ORDER BY table_name")
	if err != nil {
		return nil, err
	}
	taken := &snapshot{kept: map[string]map[string]bool{}}
	if taken.modules, err = s.require(modulesTable); err != nil {
		return nil, err
	}
	if err := s.each(ctx, selection{table: modulesTable}, func(page []row) error {
		taken.installed = append(taken.installed, page...)
		return nil
	}); err != nil {
		return nil, err
	}
	for _, name := range bases {
		known := s.tables[name]
		if known == nil {
			continue
		}
		if known.column("id") == nil {
			filled, err := database.Exists(ctx, db, "SELECT 1 FROM "+database.Quote(name))
			if err != nil {
				return nil, err
			}
			if filled {
				taken.untraced = append(taken.untraced, name)
			} else {
				taken.kept[name] = nil
			}
			continue
		}
		ids, err := known.ids(ctx, db)
		if err != nil {
			return nil, err
		}
		if len(ids) > mostTraced {
			taken.untraced = append(taken.untraced, name)
			continue
		}
		taken.kept[name] = map[string]bool{}
		for _, id := range ids {
			taken.kept[name][id] = true
		}
	}
	return taken, nil
}

func (s *snapshot) undo(ctx context.Context) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Session(ctx, func(session *database.Session) error {
		if _, err := database.Exec(ctx, session, "SET FOREIGN_KEY_CHECKS = 0"); err != nil {
			return err
		}
		var failure error
		for name, kept := range s.kept {
			if err := undoTable(ctx, session, name, kept); err != nil {
				failure = err
			}
		}
		return errors.Join(failure, s.undoModules(ctx, session))
	})
}

func (s *snapshot) undoModules(ctx context.Context, session *database.Session) error {
	if _, err := database.Exec(ctx, session, "DELETE FROM "+database.Quote(modulesTable)); err != nil {
		return err
	}
	for _, line := range s.installed {
		if err := s.modules.insert(ctx, session, line, false); err != nil {
			return err
		}
	}
	return nil
}

func undoTable(ctx context.Context, session *database.Session, name string, kept map[string]bool) error {
	quoted := database.Quote(name)
	if len(kept) == 0 {
		_, err := database.Exec(ctx, session, "DELETE FROM "+quoted)
		return err
	}
	present, err := database.All(ctx, session, database.Value[string], "SELECT CAST(id AS CHAR) FROM "+quoted)
	if err != nil {
		return err
	}
	added := slices.DeleteFunc(present, func(id string) bool { return kept[id] })
	for chunk := range slices.Chunk(added, idsAtOnce) {
		if _, err := database.Run(ctx, session, database.NewStatement("DELETE FROM "+quoted+" WHERE id IN ").AddList(chunk)); err != nil {
			return err
		}
	}
	return nil
}
