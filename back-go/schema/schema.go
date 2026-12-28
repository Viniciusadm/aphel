package schema

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"aphel/database"
	"aphel/field"
	"aphel/record"
)

const (
	liveColumn    = "_live"
	longestIndex  = 768
	mostIndexed   = 8
	usualText     = 1024
	tableSettings = " ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci"
)

var reserved = []string{"id", "created_at", "updated_at", "created_by", "deleted_at", "archived_at"}

var columnTypes = map[field.Type]string{
	field.LongText: "MEDIUMTEXT", field.Document: "MEDIUMTEXT", field.Number: "DECIMAL(24,6)", field.Currency: "DECIMAL(24,6)",
	field.Date: "DATE", field.DateTime: "DATETIME(6)", field.Checkbox: "BOOLEAN", field.MultiSelect: "JSON", field.References: "JSON",
	field.Select: "VARCHAR(64)", field.URL: "VARCHAR(2048)", field.Email: "VARCHAR(320)", field.Phone: "VARCHAR(32)",
	field.User: "CHAR(36)", field.Team: "CHAR(36)", field.Record: "CHAR(36)", field.File: "CHAR(36)", field.Image: "CHAR(36)",
}

func Table(key string) string {
	sum := sha256.Sum256([]byte(key))
	return "entity_" + hex.EncodeToString(sum[:16])
}

func textLength(known *record.Field) int {
	if known.Config.MaxLength == nil {
		return usualText
	}
	return *known.Config.MaxLength
}

func columnType(known *record.Field) string {
	if known.Type == field.Text {
		return "VARCHAR(" + strconv.Itoa(textLength(known)) + ")"
	}
	return columnTypes[known.Type]
}

func owned(entity *record.Entity) []*record.Field {
	var found []*record.Field
	for index := range entity.Fields {
		if known := &entity.Fields[index]; known.Computed == "" && !known.Contributed() {
			found = append(found, known)
		}
	}
	return found
}

func live(entity *record.Entity) string {
	return fmt.Sprintf("`%s` TINYINT AS (IF(%s IS NULL, 1, NULL)) STORED", liveColumn, database.Quote(entity.DeletedColumn))
}

func Statements(entity *record.Entity) ([]string, error) {
	if entity.Storage != record.Managed {
		return nil, errors.New("only managed entities have generated schemas")
	}
	if entity.Table != Table(entity.Name()) {
		return nil, errors.New("managed storage must use its own generated table")
	}
	columns := []string{"`id` CHAR(36) NOT NULL PRIMARY KEY"}
	for _, known := range owned(entity) {
		if slices.Contains(reserved, known.StoredIn()) {
			if known.Writable() {
				return nil, fmt.Errorf("managed field %s uses a reserved writable column", known.Key)
			}
			continue
		}
		presence := " NULL"
		if known.Required {
			presence = " NOT NULL"
		}
		columns = append(columns, database.Quote(known.StoredIn())+" "+columnType(known)+presence)
	}
	columns = append(columns, "`created_by` CHAR(36) NULL", "`created_at` DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)",
		"`updated_at` DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6)")
	for _, column := range []string{entity.DeletedColumn, entity.ArchivedColumn} {
		if column != "" {
			columns = append(columns, database.Quote(column)+" DATETIME(6) NULL")
		}
	}
	if entity.DeletedColumn != "" {
		columns = append(columns, live(entity))
	}
	statements := []string{"CREATE TABLE IF NOT EXISTS " + database.Quote(entity.Table) + " (" + strings.Join(columns, ", ") + ")" + tableSettings}
	names := map[string]bool{"primary": true}
	for index := range entity.Indexes {
		declared := &entity.Indexes[index]
		if !record.ValidColumn(declared.Key) || names[declared.Key] || len(declared.Fields) == 0 || len(declared.Fields) > mostIndexed {
			return nil, fmt.Errorf("invalid entity index %s", declared.Key)
		}
		names[declared.Key] = true
		statement, err := indexStatement(entity, declared)
		if err != nil {
			return nil, err
		}
		statements = append(statements, statement)
	}
	return statements, nil
}

func many(entity *record.Entity, index *record.Index) *record.Field {
	if len(index.Fields) != 1 {
		return nil
	}
	if known := entity.Field(index.Fields[0]); known != nil && known.Type == field.References {
		return known
	}
	return nil
}

func indexStatement(entity *record.Entity, index *record.Index) (string, error) {
	if known := many(entity, index); known != nil {
		if index.Unique || known.Computed != "" || known.Contributed() {
			return "", fmt.Errorf("field %s can only have a non-unique index", known.Key)
		}
		return fmt.Sprintf("CREATE INDEX %s ON %s ((CAST(%s AS CHAR(36) ARRAY)))", database.Quote(index.Key), database.Quote(entity.Table), database.Quote(known.StoredIn())), nil
	}
	width := 0
	for _, key := range index.Fields {
		known := entity.Field(key)
		if known == nil {
			return "", fmt.Errorf("unknown index field %s", key)
		}
		if known.Computed != "" || known.Contributed() || known.Type.Among(field.LongText, field.MultiSelect, field.URL, field.References) {
			return "", fmt.Errorf("field %s cannot be indexed", key)
		}
		width += indexWidth(known)
	}
	if width > longestIndex {
		return "", fmt.Errorf("index %s exceeds the storage key limit; declare bounded text fields", index.Key)
	}
	unique := ""
	if index.Unique {
		unique = "UNIQUE "
	}
	columns := indexColumns(entity, index)
	for position := range columns {
		columns[position] = database.Quote(columns[position])
	}
	return "CREATE " + unique + "INDEX " + database.Quote(index.Key) + " ON " + database.Quote(entity.Table) + " (" + strings.Join(columns, ", ") + ")", nil
}

func indexWidth(known *record.Field) int {
	switch known.Type {
	case field.Text:
		return textLength(known)
	case field.Email:
		return 320
	case field.Select:
		return 64
	case field.User, field.Team, field.Record:
		return 36
	case field.Phone:
		return 32
	}
	return 16
}

func indexColumns(entity *record.Entity, index *record.Index) []string {
	columns := make([]string, 0, len(index.Fields)+1)
	for _, key := range index.Fields {
		columns = append(columns, entity.Field(key).StoredIn())
	}
	if index.Unique && entity.DeletedColumn != "" {
		columns = append(columns, liveColumn)
	}
	return columns
}
