package catalog

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"

	"aphel/access"
	"aphel/httpapi"
	"aphel/module"
	"aphel/version"
)

type FieldType struct {
	Key       string          `json:"key"`
	Provider  string          `json:"provider"`
	Storage   string          `json:"storage"`
	Config    json.RawMessage `json:"config"`
	Operators []string        `json:"operators"`
	Enabled   bool            `json:"enabled"`
}

type ReferenceKind struct {
	Key      string `json:"key"`
	Provider string `json:"provider"`
	Enabled  bool   `json:"enabled"`
}

type ContractKey struct {
	Key         string `json:"key"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
}

type Contract struct {
	Name     string        `json:"name"`
	Version  string        `json:"version"`
	Provider string        `json:"provider"`
	Keys     []ContractKey `json:"keys"`
}

type Plugin struct {
	Key      string   `json:"key"`
	Name     string   `json:"name"`
	Version  string   `json:"version"`
	Layer    *string  `json:"layer"`
	Runtime  string   `json:"runtime"`
	Required bool     `json:"required"`
	Enabled  bool     `json:"enabled"`
	Provides []string `json:"provides"`
	Requires []string `json:"requires"`
	Optional []string `json:"optional"`
}

type Operation struct {
	Key         string  `json:"key"`
	Module      string  `json:"module"`
	Description string  `json:"description"`
	Effect      string  `json:"effect"`
	Permission  *string `json:"permission"`
	Idempotent  bool    `json:"idempotent"`
	Durable     bool    `json:"durable"`
	Automation  bool    `json:"expose_automation"`
	Bulk        bool    `json:"expose_bulk"`
	AI          bool    `json:"expose_ai"`
	Enabled     bool    `json:"enabled"`
}

type Hook struct {
	Key         string   `json:"key"`
	Module      string   `json:"module"`
	Kind        string   `json:"kind"`
	RecordType  *string  `json:"record_type"`
	Args        *string  `json:"args"`
	Description string   `json:"description"`
	Listeners   []string `json:"listeners"`
	Enabled     bool     `json:"enabled"`
}

type Event struct {
	Type        string `json:"event_type"`
	Resource    string `json:"resource"`
	Description string `json:"description"`
}

type Permission struct {
	Permission   access.Permission `json:"permission"`
	RecordScoped bool              `json:"record_scoped"`
	Label        *string           `json:"label"`
}

type Contributor struct {
	Module string `json:"module"`
	Count  int    `json:"count"`
}

type Point struct {
	Name         string        `json:"name"`
	Contributors []Contributor `json:"contributors"`
}

type Trait struct {
	Key      string   `json:"key"`
	Entities []string `json:"entities"`
}

type Entity struct {
	Type       string `json:"record_type"`
	Storage    string `json:"storage"`
	Permission string `json:"read_permission"`
}

type NotificationKind struct {
	Kind  string `json:"kind"`
	Email bool   `json:"email_default"`
	Push  bool   `json:"push_default"`
}

type Document struct {
	Version           string             `json:"version"`
	FieldTypes        []FieldType        `json:"field_types"`
	ReferenceKinds    []ReferenceKind    `json:"reference_kinds"`
	Contracts         []Contract         `json:"contracts"`
	Plugins           []Plugin           `json:"plugins"`
	Operations        []Operation        `json:"operations"`
	Hooks             []Hook             `json:"hooks"`
	Events            []Event            `json:"events"`
	Permissions       []Permission       `json:"permissions"`
	Points            []Point            `json:"contribution_points"`
	Traits            []Trait            `json:"entity_traits"`
	Entities          []Entity           `json:"entities"`
	NotificationKinds []NotificationKind `json:"notification_kinds,omitempty"`
}

//go:embed platform.json
var platform []byte

var described = sync.OnceValue(func() Document {
	var known Document
	if err := json.Unmarshal(platform, &known); err != nil {
		panic(err)
	}
	return known
})

func Build(app *module.App, enabled func(key string) bool) *Document {
	built := described()
	built.Version = version.Current
	built.Plugins = plugins(app, built.Plugins, enabled)
	built.Permissions = permissions(app)
	built.FieldTypes = slices.Clone(built.FieldTypes)
	for index := range built.FieldTypes {
		built.FieldTypes[index].Enabled = enabled(built.FieldTypes[index].Provider)
	}
	built.ReferenceKinds = slices.Clone(built.ReferenceKinds)
	for index := range built.ReferenceKinds {
		built.ReferenceKinds[index].Enabled = enabled(built.ReferenceKinds[index].Provider)
	}
	built.Operations = slices.Clone(built.Operations)
	for index := range built.Operations {
		built.Operations[index].Enabled = enabled(built.Operations[index].Module)
	}
	built.Hooks = slices.Clone(built.Hooks)
	for index := range built.Hooks {
		built.Hooks[index].Enabled = enabled(built.Hooks[index].Module)
	}
	return &built
}

func plugins(app *module.App, described []Plugin, enabled func(string) bool) []Plugin {
	var found []Plugin
	for _, declared := range app.Modules() {
		one := Plugin{Key: declared.Key, Provides: []string{}, Requires: []string{}, Optional: []string{}}
		if index := slices.IndexFunc(described, func(known Plugin) bool { return known.Key == declared.Key }); index >= 0 {
			one = described[index]
		}
		one.Name, one.Version, one.Runtime = declared.Name, declared.Release(), "native"
		one.Required, one.Enabled = declared.Required, enabled(declared.Key)
		found = append(found, one)
	}
	slices.SortFunc(found, func(left, right Plugin) int { return strings.Compare(left.Key, right.Key) })
	return found
}

func permissions(app *module.App) []Permission {
	var found []Permission
	for _, definition := range app.Catalog() {
		found = append(found, Permission{definition.Permission, definition.RecordScoped, definition.Label})
	}
	slices.SortFunc(found, func(left, right Permission) int {
		return strings.Compare(string(left.Permission), string(right.Permission))
	})
	return found
}

func Mount(r *httpapi.Group) {
	r.Get("/platform/catalog", func(w http.ResponseWriter, r *http.Request) error {
		if err := access.Require(r.Context(), access.SystemManage); err != nil {
			return err
		}
		app, err := module.From(r.Context())
		if err != nil {
			return err
		}
		state, err := app.State(r.Context())
		if err != nil {
			return err
		}
		document := Build(app, state.Enabled)
		if err := document.extend(r.Context(), state); err != nil {
			return err
		}
		return httpapi.Answer(w, http.StatusOK, document)
	})
}
