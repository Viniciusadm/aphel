package table

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
)

type column struct {
	name    string
	audit   string
	read    string
	index   int
	json    bool
	key     bool
	fixed   bool
	audited bool
	sparse  bool
}

type Table[T any] struct {
	name    string
	columns []column
	key     int
	list    string
}

const (
	createdAt = "created_at"
	updatedAt = "updated_at"
)

func New[T any](name string) *Table[T] {
	built := &Table[T]{name: name, key: -1}
	shape := reflect.TypeFor[T]()
	var reads []string
	for index := range shape.NumField() {
		field := shape.Field(index)
		tag, ok := field.Tag.Lookup("db")
		if !ok {
			continue
		}
		parts := strings.Split(tag, ",")
		added := column{name: parts[0], read: field.Tag.Get("read"), index: index, json: storedAsJSON(field.Type)}
		options := parts[1:]
		added.key = slices.Contains(options, "key")
		added.sparse = slices.Contains(options, "sparse")
		added.audit = added.name
		for _, option := range options {
			name, renamed := strings.CutPrefix(option, "audit=")
			if renamed {
				added.audit = name
			}
			added.audited = added.audited || renamed || option == "audit"
		}
		added.fixed = added.key || added.name == createdAt || slices.Contains(options, "fixed")
		if added.key {
			built.key = index
		}
		reads = append(reads, added.expression(name))
		built.columns = append(built.columns, added)
	}
	if built.key < 0 {
		panic(fmt.Sprintf("table %s has no key column", name))
	}
	built.list = strings.Join(reads, ", ")
	return built
}

func (c column) expression(table string) string {
	if c.read != "" {
		return c.read
	}
	return database.Column(table, c.name)
}

func storedAsJSON(kind reflect.Type) bool {
	if kind.Kind() == reflect.Pointer {
		kind = kind.Elem()
	}
	if kind == reflect.TypeFor[time.Time]() || reflect.PointerTo(kind).Implements(reflect.TypeFor[sql.Scanner]()) {
		return false
	}
	return slices.Contains([]reflect.Kind{reflect.Slice, reflect.Map, reflect.Struct, reflect.Interface}, kind.Kind())
}

func (t *Table[T]) Columns() string { return t.list }

func (t *Table[T]) Name() string { return t.name }

func (t *Table[T]) Key(row *T) string { return reflect.ValueOf(row).Elem().Field(t.key).String() }

func (t *Table[T]) keyColumn() string {
	for _, known := range t.columns {
		if known.key {
			return known.name
		}
	}
	return ""
}

func (t *Table[T]) Targets(row *T) []any {
	value := reflect.ValueOf(row).Elem()
	targets := make([]any, len(t.columns))
	for index, known := range t.columns {
		targets[index] = value.Field(known.index).Addr().Interface()
		if known.json {
			targets[index] = document{targets[index], known.sparse}
		}
	}
	return targets
}

type document struct {
	target any
	sparse bool
}

func (d document) Scan(source any) error {
	switch content := source.(type) {
	case nil:
		target := reflect.ValueOf(d.target).Elem()
		target.SetZero()
		if d.sparse {
			target.Set(reflect.MakeSlice(target.Type(), 0, 0))
		}
		return nil
	case []byte:
		return json.Unmarshal(content, d.target)
	case string:
		return json.Unmarshal([]byte(content), d.target)
	}
	return fmt.Errorf("a JSON column answered %T", source)
}

func (t *Table[T]) Select(ctx context.Context, q database.Querier, rest string, arguments ...any) ([]T, error) {
	return database.All(ctx, q, t.scan, t.statement(rest), arguments...)
}

func (t *Table[T]) First(ctx context.Context, q database.Querier, rest string, arguments ...any) (*T, error) {
	return database.First(ctx, q, t.scan, t.statement(rest), arguments...)
}

func (t *Table[T]) Where(ctx context.Context, q database.Querier, rest *database.Statement) ([]T, error) {
	return database.Select(ctx, q, t.scan, database.NewStatement(t.statement("")).Append(rest))
}

func (t *Table[T]) statement(rest string) string {
	return "SELECT " + t.list + " FROM " + database.Quote(t.name) + " " + rest
}

func (t *Table[T]) scan(row database.Row) (found T, err error) {
	return found, row.Scan(t.Targets(&found)...)
}

func (t *Table[T]) Find(ctx context.Context, q database.Querier, key string) (*T, error) {
	return t.First(ctx, q, "WHERE "+database.Column(t.name, t.keyColumn())+" = ?", key)
}

func (t *Table[T]) Insert(ctx context.Context, q database.Querier, row *T) error {
	names, arguments, err := t.written(row, func(known column) bool { return true })
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, q, "INSERT INTO "+database.Quote(t.name)+" ("+strings.Join(names, ", ")+") VALUES ("+database.Marks(len(names))+")", arguments...)
	return err
}

func (t *Table[T]) InsertAll(ctx context.Context, q database.Querier, rows []T) error {
	if len(rows) == 0 {
		return nil
	}
	var names []string
	var arguments []any
	for index := range rows {
		written, values, err := t.written(&rows[index], func(column) bool { return true })
		if err != nil {
			return err
		}
		names, arguments = written, append(arguments, values...)
	}
	row := "(" + database.Marks(len(names)) + ")"
	_, err := database.Exec(ctx, q, "INSERT INTO "+database.Quote(t.name)+" ("+strings.Join(names, ", ")+") VALUES "+row+strings.Repeat(", "+row, len(rows)-1), arguments...)
	return err
}

func (t *Table[T]) Written(row *T, creating bool) map[string]any {
	written := map[string]any{}
	names, values, _ := t.written(row, func(known column) bool { return !known.key && (creating || !known.fixed) })
	for index, name := range names {
		written[strings.Trim(name, "`")] = values[index]
	}
	return written
}

func (t *Table[T]) ColumnsOf(alias string) string {
	reads := make([]string, len(t.columns))
	for index, known := range t.columns {
		reads[index] = known.expression(alias)
	}
	return strings.Join(reads, ", ")
}

func (t *Table[T]) Update(ctx context.Context, q database.Querier, row *T) error {
	names, arguments, err := t.written(row, func(known column) bool { return !known.fixed })
	if err != nil {
		return err
	}
	statement := "UPDATE " + database.Quote(t.name) + " SET " + strings.Join(names, " = ?, ") + " = ? WHERE " + database.Quote(t.keyColumn()) + " = ?"
	_, err = database.Exec(ctx, q, statement, append(arguments, t.Key(row))...)
	return err
}

func (t *Table[T]) Delete(ctx context.Context, q database.Querier, row *T) error {
	_, err := database.Exec(ctx, q, "DELETE FROM "+database.Quote(t.name)+" WHERE "+database.Quote(t.keyColumn())+" = ?", t.Key(row))
	return err
}

func (t *Table[T]) written(row *T, chosen func(column) bool) (names []string, arguments []any, err error) {
	value := reflect.ValueOf(row).Elem()
	for _, known := range t.columns {
		if known.read != "" || !chosen(known) {
			continue
		}
		argument := value.Field(known.index).Interface()
		if known.sparse && value.Field(known.index).Len() == 0 {
			argument = nil
		} else if known.json && !absent(value.Field(known.index)) {
			if argument, err = database.JSON(argument); err != nil {
				return nil, nil, err
			}
		}
		names = append(names, database.Quote(known.name))
		arguments = append(arguments, argument)
	}
	return names, arguments, nil
}

func absent(value reflect.Value) bool {
	return (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) && value.IsNil()
}

func (t *Table[T]) Touch(row *T, now time.Time, created bool) {
	value := reflect.ValueOf(row).Elem()
	for _, known := range t.columns {
		if known.name == updatedAt || created && known.name == createdAt {
			value.Field(known.index).Set(reflect.ValueOf(clock.Moment{Time: now}))
		}
	}
}

func (t *Table[T]) Version(row *T) time.Time {
	for _, known := range t.columns {
		if known.name == updatedAt {
			return reflect.ValueOf(row).Elem().Field(known.index).Interface().(clock.Moment).Time
		}
	}
	return time.Time{}
}

func (t *Table[T]) Changes(before, after *T) []change.Field {
	var changes []change.Field
	for _, known := range t.columns {
		if !known.audited {
			continue
		}
		old, updated := known.of(before == nil, reflect.ValueOf(before)), known.of(after == nil, reflect.ValueOf(after))
		if !reflect.DeepEqual(old, updated) {
			changes = append(changes, change.Field{Field: known.audit, Old: old, New: updated})
		}
	}
	slices.SortFunc(changes, func(left, right change.Field) int { return strings.Compare(left.Field, right.Field) })
	return changes
}

func (c column) of(missing bool, row reflect.Value) any {
	if missing {
		return nil
	}
	field := row.Elem().Field(c.index)
	if field.Kind() != reflect.Pointer {
		return field.Interface()
	}
	if field.IsNil() {
		return nil
	}
	return field.Elem().Interface()
}
