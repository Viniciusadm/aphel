package site

import (
	"context"
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"time"

	"aphel/contracts/site"
	"aphel/fault"
	"aphel/module"
	"aphel/organization"
)

const (
	defaultColor     = "#4f46e5"
	longestMenuLabel = 60
)

var (
	//go:embed texts.json
	writtenTexts []byte
	siteTexts    = sync.OnceValue(func() map[string]object { return catalog(writtenTexts) })
	hexColor     = regexp.MustCompile(`^#[0-9A-Fa-f]{0,8}$`)
)

func catalog(written []byte) map[string]object {
	var texts map[string]object
	if err := json.Unmarshal(written, &texts); err != nil {
		panic(err)
	}
	return texts
}

func textsFor(locale string) object {
	spoken, _, _ := strings.Cut(locale, "-")
	if texts, known := siteTexts()[spoken]; known {
		return texts
	}
	return siteTexts()["en"]
}

func safeColor(color *string) string {
	if color != nil && hexColor.MatchString(*color) {
		return *color
	}
	return defaultColor
}

type frameContext struct {
	settings *SiteSettings
	tools    []string
}

type siteContext struct {
	site        object
	customer    any
	customerID  string
	translation string
	tags        []string
}

type surroundings struct {
	config   *organization.Config
	settings *SiteSettings
	runtime  *siteRuntime
	language language
	current  string
	accounts bool
}

type navigator struct {
	*siteRuntime
	prefixes    *prefixes
	texts       *SiteTexts
	current     string
	translation string
	tags        []string
}

func (n *navigator) lines(ctx context.Context, items []NavigationItem) ([]any, error) {
	lines := []any{}
	for index := range items {
		line, err := n.line(ctx, &items[index])
		if err != nil {
			return nil, err
		}
		if line != nil {
			lines = append(lines, line)
		}
	}
	return lines, nil
}

func (n *navigator) line(ctx context.Context, item *NavigationItem) (any, error) {
	path, label, address := "", n.texts.labelOf(item.ID, item.Label), any(nil)
	if wanted := parseTarget(filledRaw(item.Target)); wanted != nil {
		n.tags = append(n.tags, wanted.tags()...)
		resolved, err := n.resolve(ctx, wanted, n.translation)
		if err != nil || resolved == nil {
			return nil, err
		}
		path, address = resolved.path, n.prefixes.link(resolved.path)
		if label == "" && resolved.label != nil {
			label = *resolved.label
		}
	} else if written := filled(item.URL); written != "" {
		address = n.prefixes.link(written)
		if strings.HasPrefix(written, "/") {
			path = written
		}
	}
	children, err := n.lines(ctx, item.Children)
	if err != nil || address == nil && len(children) == 0 {
		return nil, err
	}
	active := path != "" && isActive(path, n.current)
	for _, child := range children {
		active = active || at(child, "active") == true
	}
	letters := []rune(label)
	return object{"label": string(letters[:min(len(letters), longestMenuLabel)]), "url": address, "active": active, "children": children}, nil
}

func publicTools(ctx context.Context) ([]string, error) {
	paths, err := module.Extensions[module.PublicPath](ctx)
	tools := make([]string, len(paths))
	for index, path := range paths {
		tools[index] = string(path)
	}
	return tools, err
}

func (s *surroundings) context(ctx context.Context, customer *site.Customer) (*siteContext, error) {
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	if profile == nil {
		return nil, fault.New(fault.NotFound, "", "the organization is not installed")
	}
	tools, err := publicTools(ctx)
	if err != nil {
		return nil, err
	}
	prefix, locale := s.language.prefix(), s.language.locale(profile)
	texts := s.settings.textsIn(s.language.code)
	within := &prefixes{prefix, s.language.mount, tools}
	menu := &navigator{siteRuntime: s.runtime, prefixes: within, texts: texts, current: s.current, translation: s.language.code}
	lines, err := menu.lines(ctx, s.settings.Navigation)
	if err != nil {
		return nil, err
	}
	look, err := resolvedAppearance(ctx, nil)
	if err != nil {
		return nil, err
	}
	origin := originOf(strings.TrimRight(s.config.SiteBaseURL(), "/"))
	shown := object{
		"appearance": look, "name": profile.Name, "locale": locale, "language": locale,
		"alternates": s.language.alternates(profile.Locale, locale, origin, s.current),
		"color":      safeColor(profile.PrimaryColor), "prefix": prefix, "mount": s.language.mount, "tools": tools,
		"home": prefix + "/", "search": prefix + searchPath(locale), "year": time.Now().UTC().Format("2006"),
		"texts": textsFor(locale), "base_url": origin + prefix, "indexing": s.settings.Indexing, "scrollbar": s.settings.Scrollbar,
		"menu": lines, "logo_url": logoAddress(profile), "account": nil,
	}
	if s.accounts {
		paths := accountPathsIn(locale)
		shown["account"] = paths.addresses(prefix)
	}
	found := &siteContext{site: shown, translation: s.language.code, tags: menu.tags}
	if customer != nil {
		if found.customer, err = plain(customer); err != nil {
			return nil, err
		}
		found.customerID = customer.ID
	}
	if err := (&frameContext{s.settings, tools}).apply(shown, look); err != nil {
		return nil, err
	}
	return found, decorate(ctx, s.runtime, shown, prefix, s.current)
}

func logoAddress(profile *organization.Profile) any {
	for _, file := range []*string{profile.Logo, profile.Icon} {
		if file != nil {
			return publicBase + "/logo?v=" + *file
		}
	}
	return nil
}
