package sitepack

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/contracts/site"
)

const (
	mostIslands  = 30
	mostSources  = 10
	longestLabel = 60
	longestKey   = 40
)

var (
	island     = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)
	schemaType = regexp.MustCompile(`^[A-Z][A-Za-z0-9]{0,39}$`)
	hostName   = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)
)

func ValidIsland(name string) bool { return island.MatchString(name) }

func ValidSource(source string) bool {
	host, secure := strings.CutPrefix(source, "https://")
	host = strings.TrimPrefix(host, "*.")
	if split := strings.LastIndex(host, ":"); split >= 0 {
		if _, err := strconv.ParseUint(host[split+1:], 10, 16); err != nil {
			return false
		}
		host = host[:split]
	}
	return secure && hostName.MatchString(host)
}

type checker struct {
	bundle    *site.Bundle
	templates map[string]bool
	shapes    map[string]string
	problems  []string
}

func (c *checker) add(format string, arguments ...any) {
	c.problems = append(c.problems, fmt.Sprintf(format, arguments...))
}

func Check(bundle *site.Bundle) []string {
	c := &checker{bundle: bundle, templates: map[string]bool{}, shapes: map[string]string{}}
	for _, template := range bundle.Templates {
		c.templates[template.Name] = true
	}
	c.exposures()
	keys := map[string]bool{}
	for index := range bundle.Pages {
		c.page(&bundle.Pages[index], keys)
	}
	c.islands()
	c.account()
	c.theme()
	c.problems = append(c.problems, checkTemplates(bundle)...)
	return c.problems
}

func (c *checker) exposures() {
	exposed := map[string]bool{}
	for index := range c.bundle.Exposures {
		exposure := &c.bundle.Exposures[index]
		if exposed[exposure.Entity] {
			c.add("site.public: %s is declared more than once", exposure.Entity)
		}
		exposed[exposure.Entity] = true
		for _, field := range sorted(exposure.Conditions) {
			if !exposure.Exposes(field) {
				c.add("site.public %s: the condition field %s must also be listed in fields", exposure.Entity, field)
			}
		}
	}
}

func (c *checker) page(page *site.Page, keys map[string]bool) {
	label := "site.pages " + page.Key
	if len(page.Key) > longestKey || !identifier.MatchString(page.Key) {
		c.add("%s: the key uses lowercase letters, digits and _", label)
	}
	if keys[page.Key] {
		c.add("%s: the key is repeated", label)
	}
	keys[page.Key] = true
	c.seo(page, label)
	path, err := ParsePath(page.Path)
	if err != nil {
		c.add("%s: %s", label, err)
		return
	}
	c.data(page, path, label)
	c.reserved(page, path, label)
	c.prefix(page, path, label)
	c.term(page, path, label)
	shape := path.Shape()
	if page.Prefix != nil {
		shape = page.Prefix.Entity + ":" + shape
	}
	if other, taken := c.shapes[shape]; taken {
		c.add("%s: the path overlaps page %s", label, other)
	}
	c.shapes[shape] = page.Key
	c.template(page, label)
	c.source(page, path, label)
}

func (c *checker) seo(page *site.Page, label string) {
	if page.SEO.Schema != nil && !schemaType.MatchString(*page.SEO.Schema) {
		c.add("%s: seo.schema is a schema.org type such as Product or Article", label)
	}
	if page.Feed && page.Source.Kind != site.List {
		c.add("%s: feed needs a list page", label)
	}
	for _, expression := range []struct {
		name   string
		source *string
	}{{"structured_data", page.SEO.StructuredData}, {"author", page.SEO.Author}, {"published", page.SEO.Published}, {"modified", page.SEO.Modified}} {
		if expression.source == nil {
			continue
		}
		if err := parses(*expression.source); err != nil {
			c.add("%s: seo.%s: %s", label, expression.name, err)
		}
	}
}

func (c *checker) data(page *site.Page, path Path, label string) {
	if page.Data == nil {
		return
	}
	data, err := ParsePath(*page.Data)
	if err != nil {
		c.add("%s: data %s", label, err)
		return
	}
	for _, name := range data.Parameters() {
		if !slices.Contains(path.Parameters(), name) {
			c.add("%s: data uses {%s}, which is not a parameter of the page path", label, name)
		}
	}
}

func (c *checker) reserved(page *site.Page, path Path, label string) {
	shape := path.Shape()
	if slices.ContainsFunc(site.ReservedPrefixes, func(prefix string) bool { return shape == prefix || strings.HasPrefix(shape, prefix+"/") }) {
		c.add("%s: %s is reserved for the customer account pages", label, page.Path)
	}
	if slices.Contains(site.SearchPaths, shape) {
		c.add("%s: %s is reserved for the site search", label, page.Path)
	}
	if page.CustomerField != nil {
		switch exposure := c.bundle.Exposure(page.Source.Entity); {
		case page.Source.Kind == site.Static || exposure == nil:
			c.add("%s: customer_field needs a page with an entity", label)
		case !exposure.Exposes(*page.CustomerField):
			c.add("%s: customer_field %s must be a public field of the entity", label, *page.CustomerField)
		}
	}
	if shape == site.SitemapPath || shape == site.RobotsPath {
		c.add("%s: %s is reserved for the site", label, page.Path)
	}
}

func (c *checker) prefix(page *site.Page, path Path, label string) {
	prefix := page.Prefix
	if prefix == nil {
		return
	}
	if exposure := c.bundle.Exposure(prefix.Entity); exposure == nil {
		c.add("%s: the prefix entity %s is not listed in site.public", label, prefix.Entity)
	} else {
		for _, field := range append([]string{prefix.Field}, sorted(prefix.Conditions)...) {
			if !exposure.Exposes(field) {
				c.add("%s: the prefix field %s is not public", label, field)
			}
		}
	}
	if page.NeedsCustomer() {
		c.add("%s: a page with a prefix cannot require a customer", label)
	}
	if slices.Contains(path.Parameters(), site.PrefixParameter) {
		c.add("%s: {%s} is filled by the prefix and cannot be in the path", label, site.PrefixParameter)
	}
	if page.Source.Kind == site.Static || page.Source.Kind == site.Single {
		c.add("%s: a page with a prefix lists or shows records of its entity", label)
	}
	if exposure := c.bundle.Exposure(page.Source.Entity); exposure != nil && !exposure.Exposes(prefix.Scope) {
		c.add("%s: the scope field %s is not public", label, prefix.Scope)
	}
}

func (c *checker) term(page *site.Page, path Path, label string) {
	if page.Term == nil {
		return
	}
	if page.Source.Kind != site.List {
		c.add("%s: a page with a term lists records", label)
	}
	if !slices.Contains(path.Parameters(), site.TermParameter) {
		c.add("%s: a page with a term needs {%s} in the path", label, site.TermParameter)
	}
	if exposure := c.bundle.Exposure(page.Source.Entity); exposure != nil && !exposure.Exposes(page.Term.Field) {
		c.add("%s: the term field %s is not public", label, page.Term.Field)
	}
}

func (c *checker) template(page *site.Page, label string) {
	blocks := func(name string) bool { return c.templates["site/templates/"+name+".json"] }
	switch {
	case page.Template != "" && !c.templates[page.Template]:
		c.add("%s: the template %s is not in the package", label, page.Template)
	case page.Template == "" && !blocks(page.Key) && (page.Source.Kind != site.List || !blocks("archive") && !blocks("index")):
		c.add("%s: add site/templates/%s.json or a template file", label, page.Key)
	}
}

func (c *checker) source(page *site.Page, path Path, label string) {
	parameters := path.Parameters()
	if page.Source.Kind == site.Static {
		if len(parameters) > 0 && page.Data == nil {
			c.add("%s: a page without entity has parameters only when it declares data", label)
		}
		return
	}
	exposure := c.bundle.Exposure(page.Source.Entity)
	if exposure == nil {
		c.add("%s: the entity %s is not listed in site.public", label, page.Source.Entity)
		return
	}
	switch page.Source.Kind {
	case site.Record:
		match := page.Source.MatchField
		if !slices.Equal(parameters, []string{match}) {
			c.add("%s: the path must have exactly the parameter {%s}", label, match)
		}
		if !exposure.Exposes(match) {
			c.add("%s: the field %s is not public", label, match)
		}
	case site.Single:
		if len(parameters) > 0 {
			c.add("%s: a page with where has no parameters", label)
		}
		for _, field := range sorted(page.Source.Conditions) {
			if !exposure.Exposes(field) {
				c.add("%s: the where field %s is not public", label, field)
			}
		}
	case site.List:
		c.list(page, exposure, parameters, label)
	}
}

func (c *checker) list(page *site.Page, exposure *site.Exposure, parameters []string, label string) {
	if slices.ContainsFunc(parameters, func(name string) bool { return page.Term == nil || name != site.TermParameter }) {
		c.add("%s: a list page has no parameters other than {%s} of a term page", label, site.TermParameter)
	}
	if page.Source.PerPage < 1 || page.Source.PerPage > site.MostPerPage {
		c.add("%s: per_page must be between 1 and %d", label, site.MostPerPage)
	}
	if page.Source.Sort == nil {
		return
	}
	for item := range strings.SplitSeq(*page.Source.Sort, ",") {
		if field := strings.TrimLeft(strings.TrimSpace(item), "-+"); field != "" && !exposure.Exposes(field) {
			c.add("%s: the sort field %s is not public", label, field)
		}
	}
}

func (c *checker) islands() {
	if len(c.bundle.Islands) > mostIslands {
		c.add("site/islands: at most %d islands", mostIslands)
	}
	for _, name := range c.bundle.Islands {
		if !ValidIsland(name) {
			c.add("site/islands/%s.js: names use lowercase letters, digits, - and _", name)
		}
	}
	for _, directive := range c.bundle.CSP.Directives() {
		if len(directive.Sources) > mostSources {
			c.add("site.csp %s: at most %d sources", directive.Name, mostSources)
		}
		for _, source := range directive.Sources {
			if !ValidSource(source) {
				c.add("site.csp %s: %s must be an https origin such as https://js.example.com or https://*.example.com", directive.Name, source)
			}
		}
	}
}

func validLabel(written string) bool {
	return strings.TrimSpace(written) != "" && utf8.RuneCountInString(written) <= longestLabel
}

func (c *checker) account() {
	for _, item := range c.bundle.Account {
		label := "site.account " + item.Key
		linked := slices.IndexFunc(c.bundle.Pages, func(page site.Page) bool { return page.Key == item.Page })
		switch {
		case linked < 0:
			c.add("%s: the page %s does not exist", label, item.Page)
		case !c.bundle.Pages[linked].NeedsCustomer():
			c.add("%s: the page %s must declare requires_customer or customer_field", label, item.Page)
		default:
			if path, err := ParsePath(c.bundle.Pages[linked].Path); err == nil && len(path.Parameters()) > 0 {
				c.add("%s: the page %s has parameters and cannot be linked", label, item.Page)
			}
		}
		if !validLabel(item.Label) {
			c.add("%s: the label must have between 1 and %d characters", label, longestLabel)
		}
	}
}

func (c *checker) theme() {
	theme := c.bundle.Theme
	if theme == nil {
		return
	}
	if !validLabel(theme.Name) {
		c.add("site.theme: the name must have between 1 and %d characters", longestLabel)
	}
	designed := slices.ContainsFunc(c.bundle.Templates, func(template site.Template) bool {
		return template.Name == site.ThemeLayout || template.Name == "site/theme/styles.json" ||
			strings.HasPrefix(template.Name, "site/theme/templates/") || strings.HasPrefix(template.Name, "site/theme/parts/")
	})
	if !designed {
		c.add("site.theme: the package needs %s or site/theme/styles.json", site.ThemeLayout)
	}
}
