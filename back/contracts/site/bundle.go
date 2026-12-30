package site

import (
	"encoding/json"
	"slices"
	"strings"
)

type Bundle struct {
	Owner     string     `json:"owner"`
	Name      *string    `json:"name"`
	Revision  string     `json:"revision"`
	Pages     []Page     `json:"pages"`
	Exposures []Exposure `json:"exposures"`
	Templates []Template `json:"templates"`
	Theme     *Theme     `json:"theme"`
	Islands   []string   `json:"islands,default"`
	CSP       CSP        `json:"csp,default"`
	Account   []MenuItem `json:"account,default"`
}

type CSP struct {
	Script  []string `json:"script,default"`
	Style   []string `json:"style,default"`
	Image   []string `json:"img,default"`
	Font    []string `json:"font,default"`
	Connect []string `json:"connect,default"`
	Frame   []string `json:"frame,default"`
}

type Directive struct {
	Name    string
	Sources []string
}

func (c *CSP) Directives() []Directive {
	return []Directive{
		{"script-src", c.Script}, {"style-src", c.Style}, {"img-src", c.Image},
		{"font-src", c.Font}, {"connect-src", c.Connect}, {"frame-src", c.Frame},
	}
}

func (c *CSP) Empty() bool {
	return !slices.ContainsFunc(c.Directives(), func(directive Directive) bool { return len(directive.Sources) > 0 })
}

type MenuItem struct {
	Key    string            `json:"key"`
	Label  string            `json:"label"`
	Page   string            `json:"page"`
	Labels map[string]string `json:"labels,default"`
}

func (m *MenuItem) LabelFor(language string) string {
	for known, label := range m.Labels {
		if strings.EqualFold(known, language) {
			return label
		}
	}
	return m.Label
}

type Appearance struct {
	Defaults   map[string]any `json:"defaults,default"`
	Properties []string       `json:"properties,default"`
}

type Theme struct {
	Name        string     `json:"name"`
	Description *string    `json:"description"`
	Appearance  Appearance `json:"appearance,default"`
}

type Page struct {
	Key              string  `json:"key"`
	Path             string  `json:"path"`
	Template         string  `json:"template"`
	Source           Source  `json:"source"`
	Title            *string `json:"title"`
	SEO              SEO     `json:"seo,default"`
	Data             *string `json:"data"`
	RequiresCustomer bool    `json:"requires_customer,default"`
	CustomerField    *string `json:"customer_field"`
	Prefix           *Prefix `json:"prefix"`
	Term             *Term   `json:"term"`
	Feed             bool    `json:"feed,default"`
}

func (p *Page) NeedsCustomer() bool { return p.RequiresCustomer || p.CustomerField != nil }

type Term struct {
	Field      string `json:"field"`
	Vocabulary string `json:"vocabulary"`
}

type Prefix struct {
	Entity     string         `json:"entity"`
	Field      string         `json:"field"`
	Conditions map[string]any `json:"conditions,default"`
	Scope      string         `json:"scope"`
}

type SEO struct {
	Description    *string `json:"description"`
	Image          *string `json:"image"`
	NoIndex        bool    `json:"noindex,default"`
	Schema         *string `json:"schema"`
	StructuredData *string `json:"structured_data"`
	Author         *string `json:"author"`
	Published      *string `json:"published"`
	Modified       *string `json:"modified"`
}

type SourceKind string

const (
	Static SourceKind = "static"
	Record SourceKind = "record"
	Single SourceKind = "single"
	List   SourceKind = "list"
)

func (SourceKind) Choices() []string { return []string{"static", "record", "single", "list"} }

type Source struct {
	Kind       SourceKind     `json:"kind"`
	Entity     string         `json:"entity,default"`
	MatchField string         `json:"match_field,default"`
	Conditions map[string]any `json:"conditions,default"`
	Sort       *string        `json:"sort"`
	PerPage    int            `json:"per_page,default"`
}

func (s Source) MarshalJSON() ([]byte, error) {
	shown := map[string]any{"kind": s.Kind}
	if s.Kind != Static {
		shown["entity"] = s.Entity
	}
	switch s.Kind {
	case Record:
		shown["match_field"] = s.MatchField
	case Single:
		shown["conditions"] = s.Conditions
	case List:
		shown["sort"], shown["per_page"] = s.Sort, s.PerPage
	}
	return json.Marshal(shown)
}

type Exposure struct {
	Entity     string          `json:"entity"`
	Fields     []string        `json:"fields"`
	Conditions map[string]any  `json:"conditions"`
	Filter     json.RawMessage `json:"filter,omitempty"`
	Images     bool            `json:"images,default"`
}

var alwaysPublic = []string{"id", "created_at", "updated_at"}

func (e *Exposure) Shown() []string { return slices.Compact(slices.Concat(alwaysPublic, e.Fields)) }

func AlwaysPublic(field string) bool { return slices.Contains(alwaysPublic, field) }

func (e *Exposure) Exposes(field string) bool {
	return slices.Contains(alwaysPublic, field) || slices.Contains(e.Fields, strings.TrimSuffix(field, TranslationsSuffix))
}

func (b *Bundle) Exposure(entity string) *Exposure {
	for index := range b.Exposures {
		if b.Exposures[index].Entity == entity {
			return &b.Exposures[index]
		}
	}
	return nil
}

type Template struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}
