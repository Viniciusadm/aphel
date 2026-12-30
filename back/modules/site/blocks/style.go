package blocks

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	SpaceSteps       = 9
	mostClasses      = 5
	longestClass     = 40
	longestNumber    = 8
	largestDimension = 10_000
)

type Scope int

const (
	OnBlock Scope = iota
	OnElement
)

var (
	slugShape  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	hexShape   = regexp.MustCompile(`^#(?:[0-9A-Fa-f]{3}|[0-9A-Fa-f]{6}|[0-9A-Fa-f]{8})$`)
	classShape = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
	units      = []string{"rem", "em", "px", "%", "vw", "vh", "ch"}

	radii          = []string{"none", "sm", "md", "lg", "full"}
	shadows        = []string{"none", "sm", "md", "lg"}
	borderWidths   = []string{"0", "1", "2", "4", "8"}
	borderStyles   = []string{"solid", "dashed", "dotted"}
	fontWeights    = []string{"300", "400", "500", "600", "700", "800", "900"}
	textTransforms = []string{"none", "uppercase", "lowercase", "capitalize"}
	textAligns     = []string{"left", "center", "right"}
	decorations    = []string{"none", "underline"}
	widths         = []string{"none", "wide", "full"}
	devices        = []string{"desktop", "tablet", "mobile"}
	sides          = []string{"top", "right", "bottom", "left"}
	verticalSides  = []string{"top", "bottom"}
	blockOnly      = []string{"width", "hide_on", "classes", "variation"}

	lineHeights    = [][2]string{{"tight", "1.1"}, {"snug", "1.3"}, {"normal", "1.6"}, {"relaxed", "1.8"}, {"loose", "2"}}
	letterSpacings = [][2]string{{"tighter", "-0.04em"}, {"tight", "-0.02em"}, {"normal", "0"}, {"wide", "0.04em"}, {"wider", "0.1em"}}

	styleOptions = map[string][]string{
		"radius": radii, "shadow": shadows, "font_weight": fontWeights, "line_height": named(lineHeights),
		"letter_spacing": named(letterSpacings), "text_transform": textTransforms, "text_align": textAligns,
		"decoration": decorations, "width": widths,
	}
)

func unstyled(format string, arguments ...any) error {
	return &Problem{"block_style_invalid", "style", fmt.Sprintf(format, arguments...)}
}

func IsSlug(written string) bool { return slugShape.MatchString(written) }

func IsColor(written string) bool { return hexShape.MatchString(written) }

func IsLength(written string) bool {
	if written == "0" {
		return true
	}
	return slices.ContainsFunc(units, func(unit string) bool {
		number, matches := strings.CutSuffix(written, unit)
		if !matches || number == "" || len(number) > longestNumber || !only(number, func(letter byte) bool { return digit(letter) || letter == '.' }) {
			return false
		}
		value, err := strconv.ParseFloat(number, 64)
		return err == nil && value <= largestDimension
	})
}

func styleText(value any, key string) (string, error) {
	written, valid := value.(string)
	if !valid {
		return "", unstyled("%s must be text", key)
	}
	return written, nil
}

func Color(value any, key string) (string, error) {
	written, err := styleText(value, key)
	if err != nil {
		return "", err
	}
	if written = strings.TrimSpace(written); !IsSlug(written) && !IsColor(written) {
		return "", unstyled("%s must be a palette color or a #rrggbb code", key)
	}
	return strings.ToLower(written), nil
}

func slugOf(value any, key string) (string, error) {
	written, err := styleText(value, key)
	if err != nil {
		return "", err
	}
	if written = strings.TrimSpace(written); !IsSlug(written) {
		return "", unstyled("%s is not a valid name", key)
	}
	return written, nil
}

func option(value any, key string, options []string) (string, error) {
	written, err := styleText(value, key)
	if err == nil && !slices.Contains(options, written) {
		return "", unstyled("%s is not one of the allowed values", key)
	}
	return written, err
}

func step(value any, key string) (string, error) {
	written, valid := value.(string)
	if !valid {
		if written, valid = numberText(value); !valid {
			return "", unstyled("%s must be a spacing step", key)
		}
	}
	number, err := strconv.ParseUint(strings.TrimPrefix(written, "+"), 10, 64)
	if err != nil || number >= SpaceSteps {
		return "", unstyled("%s must be a spacing step from 0 to %d", key, SpaceSteps-1)
	}
	return strconv.FormatUint(number, 10), nil
}

func sidesOf(value any, key string, allowed []string) (Object, error) {
	source, valid := value.(Object)
	if !valid {
		return nil, unstyled("%s must be an object", key)
	}
	clean := Object{}
	for _, side := range sortedKeys(source) {
		if !slices.Contains(allowed, side) {
			return nil, unstyled("%s has an unknown side %s", key, side)
		}
		if source[side] == nil {
			continue
		}
		size, err := step(source[side], key)
		if err != nil {
			return nil, err
		}
		clean[side] = size
	}
	return clean, nil
}

func border(value any) (Object, error) {
	source, valid := value.(Object)
	if !valid {
		return nil, unstyled("border must be an object")
	}
	clean := Object{}
	for _, key := range sortedKeys(source) {
		item := source[key]
		if item == nil {
			continue
		}
		var err error
		switch key {
		case "width":
			clean[key], err = option(item, "border width", borderWidths)
		case "style":
			clean[key], err = option(item, "border style", borderStyles)
		case "color":
			clean[key], err = Color(item, "border color")
		case "radius":
			clean[key], err = option(item, "border radius", radii)
		default:
			err = unstyled("border has an unknown property %s", key)
		}
		if err != nil {
			return nil, err
		}
	}
	return clean, nil
}

func classes(value any) (string, error) {
	written, err := styleText(value, "classes")
	if err != nil {
		return "", err
	}
	list := strings.Fields(written)
	if len(list) > mostClasses || slices.ContainsFunc(list, func(class string) bool { return len(class) > longestClass || !classShape.MatchString(class) }) {
		return "", unstyled("use at most %d CSS class names with letters, digits, - and _", mostClasses)
	}
	return strings.Join(list, " "), nil
}

func hiddenOn(value any) ([]any, error) {
	list, valid := value.([]any)
	if !valid {
		return nil, unstyled("hide_on must be a list")
	}
	clean := []any{}
	for _, item := range list {
		device, err := option(item, "hide_on", devices)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(clean, any(device)) {
			clean = append(clean, device)
		}
	}
	return clean, nil
}

func property(key string, item any, scope Scope) (any, error) {
	if options, known := styleOptions[key]; known {
		return option(item, key, options)
	}
	switch key {
	case "text", "background", "link":
		return Color(item, key)
	case "gradient", "font_family", "font_size", "variation":
		return slugOf(item, key)
	case "padding":
		return sidesOf(item, key, sides)
	case "margin":
		return sidesOf(item, key, verticalSides)
	case "gap":
		return step(item, key)
	case "border":
		return border(item)
	case "hide_on":
		return hiddenOn(item)
	case "classes":
		return classes(item)
	case "hover":
		if scope == OnElement {
			hover, err := NormalizeStyle(item, OnElement)
			if _, nested := hover["hover"]; nested {
				return nil, unstyled("hover cannot be nested")
			}
			return hover, err
		}
	}
	return nil, unstyled("unknown style property %s", key)
}

func NormalizeStyle(value any, scope Scope) (Object, error) {
	clean := Object{}
	if value == nil {
		return clean, nil
	}
	source, valid := value.(Object)
	if !valid {
		return nil, unstyled("style must be an object")
	}
	for _, key := range sortedKeys(source) {
		if source[key] == nil {
			continue
		}
		if scope == OnElement && slices.Contains(blockOnly, key) {
			return nil, unstyled("%s is only available on a block", key)
		}
		cleaned, err := property(key, source[key], scope)
		if err != nil {
			return nil, err
		}
		if object, nested := cleaned.(Object); nested && len(object) == 0 {
			continue
		}
		clean[key] = cleaned
	}
	return clean, nil
}
