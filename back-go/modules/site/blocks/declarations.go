package blocks

import (
	"cmp"
	"strings"
)

func colorValue(reference string) string {
	if IsColor(reference) {
		return reference
	}
	return "var(--site-color-" + reference + ")"
}

func space(step any) string {
	written, valid := step.(string)
	if !valid {
		written = "0"
	}
	return "var(--site-space-" + written + ")"
}

func radiusValue(name string) string {
	switch name {
	case "none":
		return "0"
	case "full":
		return "9999px"
	}
	return "var(--site-radius-" + name + ")"
}

func shadowValue(name string) string {
	if name == "none" {
		return name
	}
	return "var(--site-shadow-" + name + ")"
}

func lookup(options [][2]string) func(string) string {
	return func(name string) string {
		for _, option := range options {
			if option[0] == name {
				return option[1]
			}
		}
		return ""
	}
}

func variable(kind string) func(string) string {
	return func(name string) string { return "var(--site-" + kind + "-" + name + ")" }
}

func same(value string) string { return value }

type declaration struct {
	key      string
	property string
	value    func(string) string
}

var (
	colorDeclarations = []declaration{
		{"text", "color", colorValue}, {"background", "background-color", colorValue},
		{"gradient", "background-image", variable("gradient")}, {"link", "--blk-link", colorValue},
	}
	textDeclarations = []declaration{
		{"radius", "border-radius", radiusValue}, {"shadow", "box-shadow", shadowValue},
		{"font_family", "font-family", variable("font")}, {"font_size", "font-size", variable("size")},
		{"font_weight", "font-weight", same}, {"line_height", "line-height", lookup(lineHeights)},
		{"letter_spacing", "letter-spacing", lookup(letterSpacings)}, {"text_transform", "text-transform", same},
		{"text_align", "text-align", same}, {"decoration", "text-decoration-line", same},
	}
)

func declared(style Object, known []declaration) []string {
	var written []string
	for _, entry := range known {
		if value, valid := style[entry.key].(string); valid {
			written = append(written, entry.property+":"+entry.value(value))
		}
	}
	return written
}

func borderDeclarations(value any) []string {
	border, _ := value.(Object)
	var written []string
	if width, valid := border["width"].(string); valid {
		if width != "0" {
			width += "px"
		}
		written = append(written, "border-width:"+width, "border-style:"+cmp.Or(Text(border["style"]), "solid"))
	}
	return append(written, declared(border, []declaration{{"color", "border-color", colorValue}, {"radius", "border-radius", radiusValue}})...)
}

func Declarations(value any) []string {
	style, _ := value.(Object)
	written := declared(style, colorDeclarations)
	for _, property := range []string{"padding", "margin"} {
		chosen, _ := style[property].(Object)
		for _, side := range sides {
			if step, present := chosen[side]; present {
				written = append(written, property+"-"+side+":"+space(step))
			}
		}
	}
	if gap, present := style["gap"]; present {
		written = append(written, "--blk-gap:"+space(gap))
	}
	written = append(written, borderDeclarations(style["border"])...)
	return append(written, declared(style, textDeclarations)...)
}

func Classes(value any) []string {
	style, _ := value.(Object)
	var names []string
	if width := Text(style["width"]); width == "wide" || width == "full" {
		names = append(names, "is-"+width)
	}
	hidden, _ := style["hide_on"].([]any)
	for _, device := range hidden {
		if name, valid := device.(string); valid {
			names = append(names, "hide-"+name)
		}
	}
	if _, linked := style["link"]; linked {
		names = append(names, "has-link-color")
	}
	if variation, valid := style["variation"].(string); valid {
		names = append(names, "is-style-"+variation)
	}
	return append(names, strings.Fields(Text(style["classes"]))...)
}
