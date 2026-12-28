package site

import (
	"regexp"
	"slices"
	"unicode"
	"unicode/utf8"

	"aphel/fault"
	"aphel/modules/site/blocks"
	"aphel/modules/site/styles"
	"aphel/payload"
)

const (
	codeAppearance  = "site_appearance_invalid"
	codeUnavailable = "site_appearance_unavailable"
	codePending     = "site_appearance_pending"
	codeStyles      = "site_styles_invalid"
	longestSiteName = 120
)

var (
	themeShape = regexp.MustCompile(`^[a-z0-9_]{0,64}$`)
	colorShape = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	imageKeys  = []string{"logo", "dark_logo", "icon"}
	properties = declaredProperties()
)

type property struct {
	Key     string   `json:"key"`
	Group   string   `json:"group"`
	Kind    string   `json:"kind"`
	Default any      `json:"default"`
	Options []string `json:"options"`
}

type preset struct {
	Key    string `json:"key"`
	Values object `json:"values"`
}

func declaredProperties() []property {
	plain := func(key, group, kind string, usual any) property {
		return property{key, group, kind, usual, []string{}}
	}
	choice := func(key string, options ...string) property {
		return property{key, "pages", "select", options[0], options}
	}
	return []property{
		plain("sticky_header", "frame", "boolean", false),
		plain("name", "identity", "text", nil), plain("tagline", "identity", "text", nil),
		plain("logo", "identity", "file", nil), plain("dark_logo", "identity", "file", nil), plain("icon", "identity", "file", nil),
		plain("variation", "identity", "variation", "default"),
		plain("styles", "styles", "styles", object{}),
		plain("theme", "identity", "theme", ""),
		choice("account_style", "card", "plain"), choice("account_link", "collapsed", "expanded"),
		choice("islands_navigation", "side", "top"), choice("islands_header", "tinted", "plain"),
		plain("islands_summary", "pages", "boolean", true),
		plain("header", "frame", "frame", nil), plain("footer", "frame", "frame", nil), plain("translations", "frame", "frame", nil),
	}
}

func presets() []preset {
	found := make([]preset, len(styles.Variations))
	for index, variation := range styles.Variations {
		found[index] = preset{variation.Key, object{"variation": variation.Key}}
	}
	return found
}

func badAppearance(message string) error {
	return fault.New(fault.Validation, codeAppearance, message)
}

func checkedAppearance(written any) (object, error) {
	values, valid := written.(object)
	if !valid {
		return nil, badAppearance("appearance must be an object")
	}
	for _, key := range sortedKeys(values) {
		index := slices.IndexFunc(properties, func(known property) bool { return known.Key == key })
		if index < 0 {
			return nil, badAppearance("unsupported appearance property: " + key)
		}
		valid, err := properties[index].accepts(values[key])
		if err != nil {
			return nil, err
		}
		if !valid {
			return nil, badAppearance("invalid appearance property: " + key)
		}
	}
	return values, nil
}

func (p *property) accepts(value any) (bool, error) {
	text, written := value.(string)
	switch p.Kind {
	case "theme":
		return written && themeShape.MatchString(text), nil
	case "color":
		return written && colorShape.MatchString(text), nil
	case "select":
		return written && slices.Contains(p.Options, text), nil
	case "boolean":
		_, boolean := value.(bool)
		return boolean, nil
	case "variation":
		return written && (text == "" || blocks.IsSlug(text)), nil
	case "styles":
		if _, err := styles.Validate(value); err != nil {
			return false, fault.New(fault.Validation, codeStyles, "invalid site styles: "+err.Error())
		}
		return true, nil
	case "frame":
		return acceptsFrame(p.Key, value), nil
	case "text":
		most := longestSiteName
		if p.Key == "tagline" {
			most = longestTagline
		}
		return value == nil || written && utf8.RuneCountInString(text) <= most && !hasControl(text), nil
	}
	return false, nil
}

func hasControl(text string) bool {
	for _, letter := range text {
		if unicode.IsControl(letter) {
			return true
		}
	}
	return false
}

func (s *SiteSettings) frame(key string, value any) error {
	switch key {
	case "header":
		s.Header = SiteHeader{}
		return payload.Convert(value, &s.Header)
	case "footer":
		s.Footer = SiteFooter{}
		return payload.Convert(value, &s.Footer)
	}
	s.Translations = nil
	return payload.Convert(value, &s.Translations)
}

func acceptsFrame(key string, value any) bool {
	settings := usualSettings()
	return value != nil && settings.frame(key, value) == nil && len(settings.frameProblems()) == 0
}

func shownProperties() object {
	values := object{}
	for _, known := range properties {
		values[known.Key] = known.Default
	}
	return values
}
