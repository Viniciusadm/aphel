package manifest

import "aphel/payload"

type Site struct {
	_       payload.Strict
	Public  []PublicEntity `json:"public,default"`
	Pages   []Page         `json:"pages,default"`
	Theme   *Theme         `json:"theme"`
	CSP     CSP            `json:"csp,default"`
	Account []AccountMenu  `json:"account,default"`
}

type CSP struct {
	_       payload.Strict
	Script  []string `json:"script,default"`
	Style   []string `json:"style,default"`
	Image   []string `json:"img,default"`
	Font    []string `json:"font,default"`
	Connect []string `json:"connect,default"`
	Frame   []string `json:"frame,default"`
}

type AccountMenu struct {
	_      payload.Strict
	Key    string            `json:"key"`
	Label  string            `json:"label"`
	Page   string            `json:"page"`
	Labels map[string]string `json:"labels,default"`
}

type Theme struct {
	_           payload.Strict
	Name        string          `json:"name"`
	Description *string         `json:"description"`
	Appearance  ThemeAppearance `json:"appearance,default"`
}

type PublicEntity struct {
	_      payload.Strict
	Entity string         `json:"entity"`
	Fields []string       `json:"fields"`
	Where  map[string]any `json:"where,default"`
	Filter any            `json:"filter,default"`
	Images bool           `json:"images,default"`
}

type Page struct {
	_                payload.Strict
	Key              string          `json:"key"`
	Path             string          `json:"path"`
	Template         string          `json:"template,default"`
	Entity           *string         `json:"entity"`
	Match            *string         `json:"match"`
	Where            *map[string]any `json:"where"`
	List             *PageList       `json:"list"`
	Title            *string         `json:"title"`
	SEO              SEO             `json:"seo,default"`
	Data             *string         `json:"data"`
	RequiresCustomer bool            `json:"requires_customer,default"`
	CustomerField    *string         `json:"customer_field"`
	Prefix           *PagePrefix     `json:"prefix"`
	Term             *PageTerm       `json:"term"`
	Feed             bool            `json:"feed,default"`
}

type PageTerm struct {
	_          payload.Strict
	Field      string `json:"field"`
	Vocabulary string `json:"vocabulary"`
}

type PagePrefix struct {
	_      payload.Strict
	Entity string         `json:"entity"`
	Field  string         `json:"field"`
	Where  map[string]any `json:"where,default"`
	Scope  string         `json:"scope"`
}

type SEO struct {
	_              payload.Strict
	Description    *string `json:"description"`
	Image          *string `json:"image"`
	NoIndex        bool    `json:"noindex,default"`
	Schema         *string `json:"schema"`
	StructuredData *string `json:"structured_data"`
	Author         *string `json:"author"`
	Published      *string `json:"published"`
	Modified       *string `json:"modified"`
}

type PageList struct {
	_       payload.Strict
	Sort    *string `json:"sort"`
	PerPage uint64  `json:"per_page,default"`
}

func (l *PageList) Defaults() { l.PerPage = 10 }

type ThemeAppearance struct {
	_          payload.Strict
	Defaults   map[string]any `json:"defaults,default"`
	Properties []string       `json:"properties,default"`
}
