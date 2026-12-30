package sitepack

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"aphel/contracts/site"

	minijinja "github.com/mitsuhiko/minijinja/minijinja-go/v3"
)

var reference = regexp.MustCompile(`^(?:include|extends|import|from)\s+(?:"([^"]*)"|'([^']*)')`)

func TemplateName(owner, path string) string { return owner + "/" + path }

func JoinTemplate(name, parent, theme string) string {
	if name == site.LayoutTemplate || strings.Contains(name, "/") && !strings.HasPrefix(name, "site/") {
		return name
	}
	owner, _, owned := strings.Cut(parent, "/")
	switch shared := parent == site.LayoutTemplate || strings.HasPrefix(parent, "aphel/"); {
	case shared && theme != "":
		return TemplateName(theme, name)
	case !shared && owned:
		return TemplateName(owner, name)
	}
	return name
}

func parses(source string) error {
	_, err := minijinja.NewEnvironment().TemplateFromString(source)
	return err
}

func references(source string) []string {
	var found []string
	for _, block := range strings.Split(source, "{%")[1:] {
		tag, _, _ := strings.Cut(block, "%}")
		tag = strings.TrimSpace(strings.Trim(tag, "-+"))
		if strings.Contains(tag, "ignore missing") {
			continue
		}
		if named := reference.FindStringSubmatch(tag); named != nil {
			found = append(found, named[1]+named[2])
		}
	}
	return found
}

func checkTemplates(bundle *site.Bundle) []string {
	known := map[string]bool{}
	for _, name := range site.BuiltinTemplates {
		known[name] = true
	}
	for _, template := range bundle.Templates {
		known[TemplateName(bundle.Owner, template.Name)] = true
	}
	var broken, missing []string
	for _, template := range bundle.Templates {
		if !strings.HasSuffix(template.Name, ".html") {
			continue
		}
		if err := parses(template.Source); err != nil {
			broken = append(broken, fmt.Sprintf("%s: %s", template.Name, err))
		}
		parent := TemplateName(bundle.Owner, template.Name)
		for _, name := range references(template.Source) {
			if !known[JoinTemplate(name, parent, "")] {
				missing = append(missing, fmt.Sprintf("%s: the template %s does not exist", template.Name, name))
			}
		}
	}
	return slices.Concat(broken, missing)
}
