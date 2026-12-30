package record_layouts

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"aphel/fault"
	"aphel/fields"
	"aphel/query"
)

const (
	mostTabs     = 10
	mostSections = 20
	mostColumns  = 3
	mostFields   = 300
	longestLabel = 80
	longestID    = 64
	idCharacters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_"
)

type checker struct {
	set      *fields.Set
	context  Context
	problems fault.Problems
	tabs     map[string]bool
	sections map[string]bool
	placed   map[string]string
	order    []*Field
}

func (l *FormLayout) check(ctx context.Context, set *fields.Set, wanted Context) (fault.Problems, error) {
	c := &checker{set: set, context: wanted, tabs: map[string]bool{}, sections: map[string]bool{}, placed: map[string]string{}}
	c.between("layout.tabs", len(l.Tabs), mostTabs, "tabs")
	for index := range l.Tabs {
		c.tab(&l.Tabs[index], fmt.Sprintf("layout.tabs.%d", index))
	}
	if len(c.placed) > mostFields {
		c.problems.Check("layout", fmt.Sprintf("a layout can have at most %d fields", mostFields))
	}
	for _, field := range c.order {
		if err := c.rules(ctx, field); err != nil {
			return nil, err
		}
	}
	return c.problems, nil
}

func (c *checker) between(path string, count, most int, what string) {
	if count == 0 || count > most {
		c.problems.Check(path, fmt.Sprintf("must have between 1 and %d %s", most, what))
	}
}

func (c *checker) heading(id, label, path string, seen map[string]bool) {
	switch {
	case id == "" || len(id) > longestID || strings.Trim(id, idCharacters) != "":
		c.problems.Check(path+".id", fmt.Sprintf("must have between 1 and %d letters, digits, '-' or '_'", longestID))
	case seen[id]:
		c.problems.Check(path+".id", "is duplicated")
	default:
		seen[id] = true
	}
	if utf8.RuneCountInString(strings.TrimSpace(label)) > longestLabel {
		c.problems.Check(path+".label", fmt.Sprintf("must have at most %d characters", longestLabel))
	}
}

func (c *checker) tab(tab *Tab, path string) {
	c.heading(tab.ID, tab.Label, path, c.tabs)
	c.between(path+".sections", len(tab.Sections), mostSections, "sections")
	for index := range tab.Sections {
		c.section(&tab.Sections[index], fmt.Sprintf("%s.sections.%d", path, index))
	}
}

func (c *checker) section(section *Section, path string) {
	c.heading(section.ID, section.Label, path, c.sections)
	c.between(path+".columns", len(section.Columns), mostColumns, "columns")
	for column := range section.Columns {
		placed := section.Columns[column].Fields
		for index := range placed {
			c.place(&placed[index], fmt.Sprintf("%s.columns.%d.fields.%d", path, column, index))
		}
	}
}

func (c *checker) place(field *Field, path string) {
	known := c.set.Find(field.Key)
	_, repeated := c.placed[field.Key]
	switch {
	case known == nil:
		c.problems.Check(path+".key", "is not a known field")
	case !known.Definition.Active:
		c.problems.Check(path+".key", "is inactive")
	case repeated:
		c.problems.Check(path+".key", "is duplicated")
	default:
		c.placed[field.Key] = path
		c.order = append(c.order, field)
	}
}

func (c *checker) rules(ctx context.Context, field *Field) error {
	path := c.placed[field.Key]
	if field.Visible != nil {
		if c.context != viewing && c.set.Find(field.Key).Definition.Required {
			c.problems.Check(path+".visible_when", "a required field cannot be hidden")
		}
		if err := c.rule(ctx, field.Visible, path+".visible_when"); err != nil {
			return err
		}
	}
	if field.Required == nil {
		return nil
	}
	if c.context == viewing {
		c.problems.Check(path+".required_when", "is not supported by view layouts")
	}
	return c.rule(ctx, field.Required, path+".required_when")
}

func (c *checker) rule(ctx context.Context, filter *query.Filter, path string) error {
	problems, err := query.CheckAmong(ctx, c.set, filter, nil)
	if err != nil {
		return err
	}
	for _, problem := range problems {
		c.problems.Check(path+strings.TrimPrefix(problem.Field, "filter"), problem.Message)
	}
	if len(problems) == 0 && !c.holds(filter) {
		c.problems.Check(path, "can only reference fields placed in this layout")
	}
	return nil
}

func (c *checker) holds(filter *query.Filter) bool {
	for index := range filter.Conditions {
		if !c.holds(&filter.Conditions[index]) {
			return false
		}
	}
	if filter.Op != "" || filter.Related != "" {
		return true
	}
	_, placed := c.placed[filter.Field]
	return placed
}
