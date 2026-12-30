package site

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"aphel/clock"
	"aphel/fault"
	"aphel/modules/site/blocks"
	"aphel/modules/site/styles"
)

const (
	codeDesign       = "site_design_invalid"
	longestContent   = 65_535
	longestDesign    = 80
	mostLanguageKeys = 10
	mostMenuItems    = 60
	mostFaces        = 12
	longestFamily    = 60
)

var (
	languageShape = regexp.MustCompile(`^[A-Za-z0-9-]{1,16}$`)
	partShape     = regexp.MustCompile(`^[A-Za-z0-9_-]{0,64}$`)
)

func badDesign(message string) error { return fault.New(fault.Validation, codeDesign, message) }

func checkedDesign(kind, text string) (string, error) {
	var content any
	var err error
	switch kind {
	case "font":
		content, err = fontContent(text)
	case "menu":
		content, err = menuContent(text)
	default:
		content, err = pageContent(text)
	}
	if err != nil {
		var problem *blocks.Problem
		if errors.As(err, &problem) {
			return "", badDesign(problem.Message)
		}
		return "", badDesign(err.Error())
	}
	return blocks.Encode(content)
}

func readDesign(text, usual, problem string) (any, error) {
	if strings.TrimSpace(text) == "" {
		text = usual
	}
	content, err := blocks.Decode(text)
	if err != nil {
		return nil, errors.New(problem)
	}
	return content, nil
}

func badName(name string) bool {
	return utf8.RuneCountInString(name) > longestDesign || hasControl(name)
}

func pageContent(text string) (any, error) {
	content, err := readDesign(text, "{}", "the design is not valid JSON")
	if err != nil {
		return nil, err
	}
	members, _ := content.(object)
	written := any([]any{})
	if given, present := members["blocks"]; present {
		written = given
	}
	source, err := blocks.Encode(written)
	if err != nil {
		return nil, err
	}
	normalized, err := blocks.Normalize(source)
	if err != nil {
		return nil, err
	}
	clean := object{"blocks": parsed(normalized)}
	if css, present := members["css"].(string); present {
		if css, err = styles.ValidateCSS(css); err != nil {
			return nil, err
		}
		if strings.TrimSpace(css) != "" {
			clean["css"] = css
		}
	}
	if name, present := members["name"].(string); present {
		if badName(name) {
			return nil, fmt.Errorf("the design name has more than %d characters", longestDesign)
		}
		clean["name"] = strings.TrimSpace(name)
	}
	if err := localizedNames(members, clean); err != nil {
		return nil, err
	}
	for _, key := range []string{"header", "footer", "category"} {
		if value, present := members[key].(string); present {
			if !partShape.MatchString(value) {
				return nil, errors.New(key + " is not a valid name")
			}
			clean[key] = value
		}
	}
	return clean, nil
}

func localizedNames(members, clean object) error {
	names, _ := members["names"].(object)
	localized := object{}
	languages := sortedKeys(names)
	for _, language := range languages[:min(len(languages), mostLanguageKeys)] {
		name, isText := names[language].(string)
		if !isText {
			continue
		}
		if !languageShape.MatchString(language) || badName(name) {
			return errors.New("the design names are not valid")
		}
		localized[language] = strings.TrimSpace(name)
	}
	if len(localized) > 0 {
		clean["names"] = localized
	}
	return nil
}

func fontContent(text string) (any, error) {
	content, err := readDesign(text, "{}", "the font is not valid JSON")
	if err != nil {
		return nil, err
	}
	family := strings.TrimSpace(textAt(content, "family"))
	strange := func(letter rune) bool {
		return !unicode.IsLetter(letter) && !unicode.IsNumber(letter) && letter != ' ' && letter != '-'
	}
	if family == "" || utf8.RuneCountInString(family) > longestFamily || strings.ContainsFunc(family, strange) {
		return nil, fmt.Errorf("the font family uses up to %d letters, digits, spaces and -", longestFamily)
	}
	declared := listAt(content, "faces")
	if len(declared) > mostFaces {
		return nil, fmt.Errorf("a font has at most %d files", mostFaces)
	}
	faces := []any{}
	for _, face := range declared {
		checked, err := fontFace(face)
		if err != nil {
			return nil, err
		}
		faces = append(faces, checked)
	}
	fallback := usually(at(content, "fallback"), "sans-serif")
	if !slices.Contains([]string{"sans-serif", "serif", "monospace"}, fallback) {
		return nil, errors.New("the fallback is sans-serif, serif or monospace")
	}
	return object{"family": family, "faces": faces, "fallback": fallback}, nil
}

func usually(value any, otherwise string) string {
	if text, isText := value.(string); isText {
		return text
	}
	return otherwise
}

func fontFace(face any) (any, error) {
	file := textAt(face, "file")
	if _, valid := clock.ParseID(file); !valid {
		return nil, errors.New("every font file must be uploaded first")
	}
	weight := blocks.Unsigned(at(face, "weight"), 400)
	if weight < 100 || weight > 900 || weight%100 != 0 {
		return nil, errors.New("the font weight goes from 100 to 900")
	}
	style := usually(at(face, "style"), "normal")
	if style != "normal" && style != "italic" {
		return nil, errors.New("the font style is normal or italic")
	}
	return object{"file": file, "weight": weight, "style": style}, nil
}

func menuContent(text string) ([]any, error) {
	content, err := readDesign(text, "[]", "the menu is not valid JSON")
	if err != nil {
		return nil, err
	}
	return menuItems(content)
}

func menuItems(content any) ([]any, error) {
	items, isList := content.([]any)
	if !isList {
		return nil, errors.New("the menu must be a list")
	}
	if len(items) > mostMenuItems {
		return nil, fmt.Errorf("a menu has at most %d items", mostMenuItems)
	}
	shown := make([]any, len(items))
	for index, item := range items {
		label, address := strings.TrimSpace(textAt(item, "label")), strings.TrimSpace(textAt(item, "url"))
		if label == "" || utf8.RuneCountInString(label) > longestDesign {
			return nil, fmt.Errorf("every menu item needs a label of up to %d characters", longestDesign)
		}
		if !blocks.IsSafeLink(address) {
			return nil, errors.New(label + ": use a site address such as /contact or an https:// address")
		}
		children := []any{}
		if nested := listAt(item, "children"); len(nested) > 0 {
			found, err := menuItems(nested)
			if err != nil {
				return nil, err
			}
			children = found
			for _, child := range children {
				delete(child.(object), "children")
			}
		}
		shown[index] = object{"label": label, "url": address, "children": children}
	}
	return shown, nil
}
