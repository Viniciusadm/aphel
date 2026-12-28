package styles

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"aphel/modules/site/blocks"
)

const (
	mostColors     = 24
	mostGradients  = 12
	mostFamilies   = 8
	mostSizes      = 12
	mostVariations = 8
	mostStops      = 4
	longestName    = 40
	longestCSS     = 64_000
	fullCircle     = 360
	uploadedFont   = "font:"
)

var (
	modes        = []string{"system", "light", "dark"}
	shapeRadii   = []string{"soft", "none", "round"}
	shapeShadows = []string{"none", "soft", "strong"}
	blockShape   = regexp.MustCompile(`^[a-z0-9_:]{1,40}$`)
	unsafeCSS    = []string{"</", "<!--", "@import", "@charset", "expression(", "javascript:", "behavior:"}
)

func object(value any, label string) (Object, error) {
	found, valid := value.(Object)
	if !valid {
		return nil, fmt.Errorf("%s must be an object", label)
	}
	return found, nil
}

func listed(value any, label string, most int) ([]any, error) {
	list, valid := value.([]any)
	switch {
	case !valid:
		return nil, fmt.Errorf("%s must be a list", label)
	case len(list) > most:
		return nil, fmt.Errorf("%s has more than %d entries", label, most)
	}
	return list, nil
}

func keepName(entry, clean Object, label string) error {
	if entry["name"] == nil {
		return nil
	}
	name, valid := entry["name"].(string)
	if !valid || blocks.Length(name) > longestName || strings.ContainsFunc(name, unicode.IsControl) {
		return fmt.Errorf("%s: the name has more than %d characters", label, longestName)
	}
	clean["name"] = strings.TrimSpace(name)
	return nil
}

func entries(value any, label, single string, most int, fill func(entry, clean Object) error) ([]any, error) {
	list, err := listed(value, label, most)
	if err != nil {
		return nil, err
	}
	clean := make([]any, len(list))
	for index, item := range list {
		entry, err := object(item, single)
		if err != nil {
			return nil, err
		}
		slug, _ := slugOf(entry)
		if !blocks.IsSlug(slug) {
			return nil, fmt.Errorf("%s: every entry needs a slug with lowercase letters, digits and -", label)
		}
		kept := Object{"slug": slug}
		if err := keepName(entry, kept, label); err != nil {
			return nil, err
		}
		if err := fill(entry, kept); err != nil {
			return nil, err
		}
		clean[index] = kept
	}
	return clean, nil
}

func fillColor(entry, clean Object) error {
	for _, key := range []string{"light", "dark"} {
		if entry[key] == nil {
			continue
		}
		color, _ := entry[key].(string)
		if !blocks.IsColor(color) {
			return fmt.Errorf("palette: %s must be a #rrggbb code", key)
		}
		clean[key] = strings.ToLower(color)
	}
	return nil
}

func fillGradient(entry, clean Object) error {
	if entry["angle"] != nil {
		angle := blocks.Unsigned(entry["angle"], fullCircle+1)
		if angle > fullCircle {
			return errors.New("gradients: the angle goes from 0 to 360")
		}
		clean["angle"] = angle
	}
	if entry["stops"] == nil {
		return nil
	}
	stops, err := listed(entry["stops"], "gradient stops", mostStops)
	if err != nil {
		return err
	}
	if len(stops) < 2 {
		return errors.New("gradients: use from 2 to 4 colors")
	}
	colors := make([]any, len(stops))
	for index, stop := range stops {
		if colors[index], err = blocks.Color(stop, "gradient color"); err != nil {
			return err
		}
	}
	clean["stops"] = colors
	return nil
}

func fillFamily(entry, clean Object) error {
	if entry["stack"] == nil {
		return nil
	}
	stack, _ := entry["stack"].(string)
	font, uploaded := strings.CutPrefix(stack, uploadedFont)
	if _, known := stackOf(stack); !known && !(uploaded && blocks.IsSlug(font)) {
		return errors.New("families: unknown font")
	}
	clean["stack"] = stack
	return nil
}

func fillSize(entry, clean Object) error {
	for _, key := range []string{"min", "max"} {
		if entry[key] == nil {
			continue
		}
		size, _ := entry[key].(string)
		if !strings.HasSuffix(size, "rem") || !blocks.IsLength(size) {
			return errors.New("sizes must be a size in rem")
		}
		clean[key] = size
	}
	return nil
}

func length(value any, label string) (any, error) {
	written, valid := value.(string)
	if value != nil && (!valid || !blocks.IsLength(written)) {
		return nil, fmt.Errorf("%s must be a length such as 1rem or 46rem", label)
	}
	return value, nil
}

func spacing(value any) (any, error) {
	source, err := object(value, "spacing")
	if err != nil {
		return nil, err
	}
	clean := Object{}
	for _, key := range slices.Sorted(maps.Keys(source)) {
		switch key {
		case "scale":
			steps, err := listed(source[key], "spacing scale", blocks.SpaceSteps)
			if err != nil {
				return nil, err
			}
			if len(steps) != blocks.SpaceSteps {
				return nil, fmt.Errorf("spacing scale needs exactly %d sizes", blocks.SpaceSteps)
			}
			for _, step := range steps {
				if _, err := length(step, "spacing scale"); err != nil {
					return nil, err
				}
			}
			clean[key] = steps
		case "content", "wide":
			width, err := length(source[key], "spacing width")
			if err != nil {
				return nil, err
			}
			if width != nil {
				clean[key] = width
			}
		default:
			return nil, fmt.Errorf("spacing has an unknown property %s", key)
		}
	}
	return clean, nil
}

func choice(value any, label string, options []string) (any, error) {
	written, valid := value.(string)
	if !valid || !slices.Contains(options, written) {
		return nil, fmt.Errorf("%s is not one of the allowed values", label)
	}
	return written, nil
}

func each(value any, label string, clean func(key string, item any) (any, error)) (any, error) {
	source, err := object(value, label)
	if err != nil {
		return nil, err
	}
	kept := Object{}
	for _, key := range slices.Sorted(maps.Keys(source)) {
		if kept[key], err = clean(key, source[key]); err != nil {
			return nil, err
		}
	}
	return kept, nil
}

func shape(key string, item any) (any, error) {
	switch key {
	case "radius":
		return choice(item, key, shapeRadii)
	case "shadow":
		return choice(item, key, shapeShadows)
	}
	return nil, fmt.Errorf("shape has an unknown property %s", key)
}

func element(value any, label string) (any, error) {
	style, err := blocks.NormalizeStyle(value, blocks.OnElement)
	if err != nil {
		return nil, fmt.Errorf("%s: %s", label, err)
	}
	return style, nil
}

func ofElement(key string, item any) (any, error) {
	if !slices.ContainsFunc(elements, func(known [2]string) bool { return known[0] == key }) {
		return nil, fmt.Errorf("elements has an unknown element %s", key)
	}
	return element(item, key)
}

func ofBlock(kind string, item any) (any, error) {
	if !blockShape.MatchString(kind) {
		return nil, fmt.Errorf("blocks has an invalid block type %s", kind)
	}
	return each(item, "block style", func(field string, setting any) (any, error) {
		switch field {
		case "style":
			return element(setting, kind)
		case "variations":
			return entries(setting, "variations", "variation", mostVariations, func(entry, clean Object) error {
				style, present := entry["style"]
				if !present {
					return nil
				}
				kept, err := element(style, kind)
				clean["style"] = kept
				return err
			})
		}
		return nil, fmt.Errorf("blocks.%s has an unknown property %s", kind, field)
	})
}

func ValidateCSS(css string) (string, error) {
	if blocks.Length(css) > longestCSS {
		return "", fmt.Errorf("the additional CSS has more than %d characters", longestCSS)
	}
	lower := strings.ToLower(css)
	if slices.ContainsFunc(unsafeCSS, func(part string) bool { return strings.Contains(lower, part) }) {
		return "", errors.New("the additional CSS cannot use @import, </, expression or javascript")
	}
	for _, part := range strings.Split(lower, "url(")[1:] {
		target := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(part), `"'`))
		local := strings.HasPrefix(target, "/") && !strings.HasPrefix(target, "//")
		if !local && !strings.HasPrefix(target, "data:image/") && !strings.HasPrefix(target, "#") {
			return "", errors.New("url() in the additional CSS can only point to the site itself")
		}
	}
	if strings.Count(css, "{") != strings.Count(css, "}") {
		return "", errors.New("the additional CSS has unbalanced braces")
	}
	return strings.ReplaceAll(css, "\r", ""), nil
}

func section(key string, item any) (any, error) {
	switch key {
	case "mode":
		return choice(item, key, modes)
	case "palette":
		return entries(item, key, "palette entry", mostColors, fillColor)
	case "gradients":
		return entries(item, key, "gradient", mostGradients, fillGradient)
	case "families":
		return entries(item, key, "font family", mostFamilies, fillFamily)
	case "sizes":
		return entries(item, key, "font size", mostSizes, fillSize)
	case "spacing":
		return spacing(item)
	case "shape":
		return each(item, key, shape)
	case "elements":
		return each(item, key, ofElement)
	case "blocks":
		return each(item, key, ofBlock)
	case "css":
		css, valid := item.(string)
		if !valid {
			return nil, errors.New("css must be text")
		}
		return ValidateCSS(css)
	}
	return nil, fmt.Errorf("styles has an unknown property %s", key)
}

func Validate(value any) (Object, error) {
	clean := Object{}
	if value == nil {
		return clean, nil
	}
	source, err := object(value, "styles")
	if err != nil {
		return nil, err
	}
	for _, key := range slices.Sorted(maps.Keys(source)) {
		if source[key] == nil {
			continue
		}
		if clean[key], err = section(key, source[key]); err != nil {
			return nil, err
		}
	}
	return clean, nil
}
