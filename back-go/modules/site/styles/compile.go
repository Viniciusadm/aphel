package styles

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"aphel/modules/site/blocks"
)

var (
	FontStacks = [][2]string{
		{"sans", `system-ui,-apple-system,"Segoe UI",Roboto,"Helvetica Neue",sans-serif`},
		{"serif", `Georgia,"Times New Roman",serif`},
		{"mono", `ui-monospace,"SF Mono","Cascadia Code","JetBrains Mono",Menlo,Consolas,monospace`},
		{"humanist", `Seravek,"Gill Sans Nova",Ubuntu,Calibri,"DejaVu Sans",source-sans-pro,sans-serif`},
		{"geometric", `Avenir,"Avenir Next",Montserrat,"Century Gothic","URW Gothic",Futura,sans-serif`},
		{"transitional", `Charter,"Bitstream Charter","Sitka Text",Cambria,"Noto Serif",Georgia,serif`},
		{"old_style", `"Iowan Old Style","Palatino Linotype","URW Palladio L",P052,"Book Antiqua",Palatino,serif`},
	}
	elements = [][2]string{
		{"body", "body"}, {"heading", "h1,h2,h3,h4,h5,h6"}, {"h1", "h1"}, {"h2", "h2"}, {"h3", "h3"}, {"h4", "h4"}, {"h5", "h5"},
		{"h6", "h6"}, {"link", "a"},
		{"button", ".blk-button-primary,a.cta,.site-search-form button,.blk-form button,.site-booking-button"},
		{"caption", "figcaption"}, {"quote", `.blk-slot[data-type="quote"]`}, {"code", ".blk-code"},
	}
	aliases = []string{
		"--bg:var(--site-color-base)", "--surface:var(--site-color-surface)", "--fg:var(--site-color-contrast)",
		"--muted:var(--site-color-muted)", "--line:var(--site-color-border)", "--accent:var(--site-color-accent)",
		"--link:var(--site-color-link)", "--on-accent:var(--site-color-on-accent)", "--site-surface:var(--site-color-surface)",
		"--site-muted:var(--site-color-muted)", "--site-border:var(--site-color-border)", "--site-accent:var(--site-color-accent)",
		"--site-radius:var(--site-radius-md)", "--site-shadow:var(--site-shadow-card)", "--site-content-width:var(--site-wide)",
		"--site-reading-width:var(--site-content)", "--site-gap:var(--site-space-5)", "--site-body-font:var(--site-font-body)",
		"--site-heading-font:var(--site-font-heading)", "--site-heading-scale:var(--site-size-5xl)",
	}
	roundness   = map[string][3]string{"none": {"0", "0", "0"}, "round": {"0.5rem", "1rem", "1.75rem"}, "soft": {"0.25rem", "0.5rem", "1rem"}}
	cardShadows = map[string]string{"soft": "0 2px 12px rgb(0 0 0/.07)", "strong": "0 8px 28px rgb(0 0 0/.19)"}
)

func stackOf(name string) (string, bool) {
	for _, stack := range FontStacks {
		if stack[0] == name {
			return stack[1], true
		}
	}
	return FontStacks[0][1], false
}

func at(value any, path ...string) any {
	for _, key := range path {
		object, _ := value.(Object)
		value = object[key]
	}
	return value
}

func textAt(value any, otherwise string, path ...string) string {
	if written, valid := at(value, path...).(string); valid {
		return written
	}
	return otherwise
}

func listAt(value any, path ...string) []any {
	list, _ := at(value, path...).([]any)
	return list
}

func entriesOf(styles any, key string) []Object {
	var found []Object
	for _, entry := range listAt(styles, key) {
		if object, valid := entry.(Object); valid {
			found = append(found, object)
		}
	}
	return found
}

func ModeOf(styles Object) string { return textAt(styles, "system", "mode") }

func rule(selector string, declarations []string) string {
	if len(declarations) == 0 {
		return ""
	}
	return selector + "{" + strings.Join(declarations, ";") + "}\n"
}

func fluid(low, high string) string {
	number := func(written string) float64 {
		value, err := strconv.ParseFloat(strings.TrimRight(written, "rem"), 64)
		if err != nil {
			return 1
		}
		return value
	}
	difference := number(high) - number(low)
	if math.Abs(difference) < 1e-15 {
		return low
	}
	return fmt.Sprintf("clamp(%s,calc(%s + %.4f * ((100vw - 20rem) / 60)),%s)", low, low, difference, high)
}

type sheet struct {
	styles Object
	faces  strings.Builder
	root   []string
	dark   []string
}

func (s *sheet) set(format string, arguments ...any) {
	s.root = append(s.root, fmt.Sprintf(format, arguments...))
}

func (s *sheet) colors() {
	for _, color := range entriesOf(s.styles, "palette") {
		slug, light := textAt(color, "", "slug"), textAt(color, "", "light")
		s.set("--site-color-%s:%s", slug, light)
		s.dark = append(s.dark, "--site-color-"+slug+":"+textAt(color, light, "dark"))
	}
	for _, gradient := range entriesOf(s.styles, "gradients") {
		var stops []string
		for _, stop := range listAt(gradient, "stops") {
			reference, valid := stop.(string)
			if !valid {
				continue
			}
			if !blocks.IsColor(reference) {
				reference = "var(--site-color-" + reference + ")"
			}
			stops = append(stops, reference)
		}
		if len(stops) >= 2 {
			s.set("--site-gradient-%s:linear-gradient(%ddeg,%s)", textAt(gradient, "", "slug"), blocks.Unsigned(gradient["angle"], 135), strings.Join(stops, ","))
		}
	}
}

func (s *sheet) uploaded(key string) string {
	font := at(s.styles, "uploaded_fonts", key)
	name := strings.ReplaceAll(textAt(font, "", "family"), `"`, "")
	for _, face := range listAt(font, "faces") {
		address, format := textAt(face, "", "url"), "woff2"
		if address == "" {
			format = ""
		}
		fmt.Fprintf(&s.faces, "@font-face{font-family:\"%s\";src:url(\"%s\") format(\"%s\"),url(\"%s\") format(\"woff\");font-weight:%d;font-style:%s;font-display:swap}\n",
			name, address, format, address, blocks.Unsigned(at(face, "weight"), 400), textAt(face, "normal", "style"))
	}
	if name == "" {
		return FontStacks[0][1]
	}
	return `"` + name + `",` + textAt(font, "sans-serif", "fallback")
}

func (s *sheet) typography() {
	for _, family := range entriesOf(s.styles, "families") {
		chosen := textAt(family, "", "stack")
		stack, _ := stackOf(chosen)
		if key, uploaded := strings.CutPrefix(chosen, uploadedFont); uploaded {
			stack = s.uploaded(key)
		}
		s.set("--site-font-%s:%s", textAt(family, "", "slug"), stack)
	}
	for _, size := range entriesOf(s.styles, "sizes") {
		if low := textAt(size, "", "min"); low != "" {
			s.set("--site-size-%s:%s", textAt(size, "", "slug"), fluid(low, textAt(size, low, "max")))
		}
	}
}

func (s *sheet) layout() {
	for step, size := range listAt(s.styles, "spacing", "scale") {
		written, valid := size.(string)
		if !valid {
			written = "0"
		}
		s.set("--site-space-%d:%s", step, written)
	}
	s.set("--site-content:%s", textAt(s.styles, "46rem", "spacing", "content"))
	s.set("--site-wide:%s", textAt(s.styles, "68rem", "spacing", "wide"))
	radii, known := roundness[textAt(s.styles, "soft", "shape", "radius")]
	if !known {
		radii = roundness["soft"]
	}
	for index, name := range []string{"sm", "md", "lg"} {
		s.set("--site-radius-%s:%s", name, radii[index])
	}
	shadow, known := cardShadows[textAt(s.styles, "none", "shape", "shadow")]
	if !known {
		shadow = "none"
	}
	s.root = append(s.root, "--site-shadow-sm:0 1px 3px rgb(0 0 0/.1)", "--site-shadow-md:0 6px 18px -6px rgb(0 0 0/.18)",
		"--site-shadow-lg:0 18px 40px -12px rgb(0 0 0/.28)", "--site-shadow-card:"+shadow)
	s.root = append(s.root, aliases...)
}

func elementRules(css *strings.Builder, styles Object) {
	for _, known := range elements {
		style := at(styles, "elements", known[0])
		css.WriteString(rule(known[1], blocks.Declarations(style)))
		if hover := at(style, "hover"); hover != nil {
			css.WriteString(rule(strings.ReplaceAll(known[1], ",", ":hover,")+":hover", blocks.Declarations(hover)))
		}
	}
	for _, line := range blocks.Declarations(Object{"radius": at(styles, "elements", "button", "radius")}) {
		if value, found := strings.CutPrefix(line, "border-radius:"); found {
			css.WriteString(rule(":root", []string{"--site-button-radius:" + value}))
		}
	}
}

func blockRules(css *strings.Builder, styles Object) {
	settings, _ := styles["blocks"].(Object)
	for _, kind := range slices.Sorted(maps.Keys(settings)) {
		selector := `.blk-slot[data-type="` + kind + `"]`
		css.WriteString(rule(selector, blocks.Declarations(at(settings[kind], "style"))))
		for _, variation := range listAt(settings[kind], "variations") {
			if slug, named := slugOf(variation); named {
				css.WriteString(rule(selector+".is-style-"+slug, blocks.Declarations(at(variation, "style"))))
			}
		}
	}
}

func Compile(styles Object) string {
	s := &sheet{styles: styles}
	s.colors()
	s.typography()
	s.layout()
	mode := ModeOf(styles)
	scheme := mode
	if mode == "system" {
		scheme = "light dark"
	}
	s.set("color-scheme:%s", scheme)
	css := &s.faces
	css.WriteString(rule(":root", s.root))
	switch mode {
	case "dark":
		css.WriteString(rule(":root", s.dark))
	case "system":
		css.WriteString("@media (prefers-color-scheme:dark){" + strings.TrimRight(rule(":root", s.dark), "\n") + "}\n")
	}
	elementRules(css, styles)
	blockRules(css, styles)
	if extra, valid := styles["css"].(string); valid {
		css.WriteString("\n" + extra + "\n")
	}
	return css.String()
}
