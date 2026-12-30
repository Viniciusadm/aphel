package org_export

import "fmt"

type report struct {
	Source          string            `json:"source_organization"`
	AphelVersion    string            `json:"source_aphel_version"`
	ExportID        string            `json:"export_id"`
	Preserved       bool              `json:"ids_preserved"`
	Configuration   any               `json:"config"`
	Records         map[string]uint64 `json:"records"`
	Datasets        map[string]uint64 `json:"datasets"`
	Files           uint64            `json:"files"`
	FileBytes       uint64            `json:"file_bytes"`
	CustomValues    uint64            `json:"custom_values"`
	Fallbacks       uint64            `json:"fallback_config_items"`
	MappedMembers   []string          `json:"mapped_members"`
	UnmappedMembers []string          `json:"unmapped_members"`
	Skipped         map[string]uint64 `json:"skipped"`
	Warnings        map[string]uint64 `json:"warnings"`
}

func (r *report) warn(message string, arguments ...any) {
	r.Warnings[fmt.Sprintf(message, arguments...)]++
}

type mapper struct {
	users  map[string]string
	moved  map[string]string
	config map[configKind]map[string]string
	owner  string
	report *report
}

func (m *mapper) user(value any) (string, bool) {
	id, _ := value.(string)
	known, found := m.users[id]
	return known, found
}

func (m *mapper) follow(value any) any {
	switch value := value.(type) {
	case string:
		if id, moved := m.moved[value]; moved {
			return id
		}
	case []any:
		followed := make([]any, len(value))
		for index := range value {
			followed[index] = m.follow(value[index])
		}
		return followed
	case map[string]any:
		followed := make(map[string]any, len(value))
		for key := range value {
			followed[key] = m.follow(value[key])
		}
		return followed
	}
	return value
}

func (m *mapper) quiet() *mapper {
	silent := *m
	silent.report = &report{Warnings: map[string]uint64{}, Skipped: map[string]uint64{}}
	return &silent
}

func (m *mapper) row(table *shape, line row) row {
	mapped := row{}
	for index := range table.columns {
		column := &table.columns[index]
		value, given := line[column.name]
		if column.generated || !given {
			continue
		}
		mapped[column.name] = value
		if value == nil {
			continue
		}
		switch role, kind := roleOf(table.name, column.name); role {
		case person:
			if user, known := m.user(value); known {
				mapped[column.name] = user
			} else if mapped[column.name] = any(m.owner); column.nullable {
				mapped[column.name] = nil
			}
		case configured:
			id, _ := value.(string)
			item, known := m.config[kind][id]
			switch {
			case known:
				mapped[column.name] = item
			case column.nullable:
				m.report.warn("%s.%s: %s not found in the destination, left empty", table.name, column.name, kind)
				mapped[column.name] = nil
			default:
				m.report.warn("%s: rows skipped because the %s does not exist in the destination", table.name, kind)
				m.report.Skipped[table.name]++
				return nil
			}
		case cleared:
			if column.nullable {
				mapped[column.name] = nil
			}
		default:
			if len(m.moved) > 0 {
				mapped[column.name] = m.follow(value)
			}
		}
	}
	return mapped
}
