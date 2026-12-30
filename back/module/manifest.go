package module

import (
	"slices"

	"aphel/payload"
	"aphel/version"
)

const (
	OldestSupported = "0.1.0"
	Compatible      = "compatible"
)

type Migration struct {
	Version     int    `json:"version"`
	Description string `json:"description"`
	File        string `json:"file"`
	SQL         string `json:"-"`
}

type Event struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

type PermissionLabel struct {
	Permission string `json:"permission"`
	Label      string `json:"label"`
}

type SettingKind string

const (
	Text     SettingKind = "text"
	LongText SettingKind = "long_text"
	Number   SettingKind = "number"
	Boolean  SettingKind = "boolean"
	Select   SettingKind = "select"
	Email    SettingKind = "email"
	URL      SettingKind = "url"
	Secret   SettingKind = "secret"
	Field    SettingKind = "field"
)

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type Setting struct {
	Key        string      `json:"key"`
	Label      string      `json:"label"`
	Help       string      `json:"help"`
	Kind       SettingKind `json:"type"`
	Required   bool        `json:"required"`
	Default    any         `json:"default"`
	Options    []Option    `json:"options"`
	Min        *int64      `json:"min"`
	Max        *int64      `json:"max"`
	RecordType string      `json:"record_type"`
	FieldTypes []string    `json:"field_types"`
}

func (s Setting) Secret() bool { return s.Kind == Secret }

func (s Setting) MarshalJSON() ([]byte, error) {
	type plain Setting
	return payload.Encode(struct {
		plain
		Help       *string  `json:"help"`
		Options    []Option `json:"options"`
		RecordType *string  `json:"record_type"`
		FieldTypes []string `json:"field_types"`
	}{plain(s), filled(s.Help), append([]Option{}, s.Options...), filled(s.RecordType), append([]string{}, s.FieldTypes...)})
}

func filled(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func (m Module) Release() string {
	if m.Version != "" {
		return m.Version
	}
	return version.Current
}

func (a *App) Modules() []Module { return a.modules }

func (a *App) Module(key string) (Module, bool) {
	index := slices.IndexFunc(a.modules, func(declared Module) bool { return declared.Key == key })
	if index < 0 {
		return Module{}, false
	}
	return a.modules[index], true
}
