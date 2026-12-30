package query

import (
	"fmt"
	"strings"
	"time"

	"aphel/database"
	"aphel/field"
	"aphel/record"
)

type test func(s *database.Statement, column string)

const (
	escape         = "!"
	deepestLineage = 64
)

var escaping = strings.NewReplacer("%", "!%", "_", "!_", "!", "!!")

func compare(sign string, value any) test {
	return func(s *database.Statement, column string) { s.Add(column+" "+sign+" ?", value) }
}

func between(low, high any) test {
	return func(s *database.Statement, column string) { s.Add(column+" BETWEEN ? AND ?", low, high) }
}

func within(from, until any) test {
	return func(s *database.Statement, column string) {
		s.Add("(1 = 1")
		if from != nil {
			s.Add(" AND "+column+" >= ?", from)
		}
		if until != nil {
			s.Add(" AND "+column+" < ?", until)
		}
		s.Add(")")
	}
}

func like(pattern string) test {
	return func(s *database.Statement, column string) { s.Add(column+" LIKE ? ESCAPE '"+escape+"'", pattern) }
}

func among(values []any) test {
	return func(s *database.Statement, column string) {
		s.Add(column+" IN ("+database.Marks(len(values))+")", values...)
	}
}

func overlapping(values []any) test {
	return func(s *database.Statement, column string) {
		s.Add("JSON_OVERLAPS("+column+", JSON_ARRAY("+database.Marks(len(values))+"))", values...)
	}
}

func containing(values []any) test {
	return func(s *database.Statement, column string) {
		s.Add("(FALSE")
		for _, value := range values {
			s.Add(" OR JSON_CONTAINS("+column+", JSON_ARRAY(?))", value)
		}
		s.Add(")")
	}
}

func filled(kind field.Type) test {
	return func(s *database.Statement, column string) {
		switch {
		case kind.Among(field.References, field.MultiSelect):
			s.Add("(" + column + " IS NOT NULL AND JSON_LENGTH(" + column + ") > 0)")
		case kind.Textual() || kind.Among(field.Select, field.User, field.Team, field.Record):
			s.Add("(" + column + " IS NOT NULL AND " + column + " <> '')")
		default:
			s.Add(column + " IS NOT NULL")
		}
	}
}

func descending(entity *record.Entity, root string) test {
	return func(s *database.Statement, column string) {
		table, parent, live := database.Quote(entity.Table), database.Quote(entity.Hierarchy.ParentColumn), ""
		if entity.DeletedColumn != "" {
			live = " AND gc." + database.Quote(entity.DeletedColumn) + " IS NULL"
		}
		s.Add(column+" IN (WITH RECURSIVE record_group (id, depth) AS (SELECT gc.id, 1 FROM "+table+" gc WHERE gc.id = ?", root)
		s.Add(fmt.Sprintf("%s UNION ALL SELECT gc.id, g.depth + 1 FROM %s gc JOIN record_group g ON gc.%s = g.id WHERE g.depth < %d%s) SELECT id FROM record_group)",
			live, table, parent, deepestLineage, live))
	}
}

func recurring(from, until time.Time, offset int) test {
	return func(s *database.Statement, column string) {
		day := "DATE(" + column + ")"
		if offset != 0 {
			day = fmt.Sprintf("DATE(DATE_ADD(%s, INTERVAL %d SECOND))", column, offset)
		}
		moved := "DATE_ADD(" + day + ", INTERVAL (? - YEAR(" + day + ")) YEAR)"
		year := from.Year()
		s.Add("("+column+" IS NOT NULL AND (CASE WHEN "+moved+" >= ? THEN "+moved+" ELSE "+moved+" END) < ?)", year, from, year, year+1, until)
	}
}
