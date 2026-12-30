package forms

import (
	"context"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/fault"
	"aphel/module"
	"aphel/organization"
)

const (
	settingTheme  = "default_theme"
	settingRadius = "default_radius"
	settingFont   = "default_font"
	settingWidth  = "default_width"
	settingLogo   = "use_logo"

	usualAccent  = "#2563eb"
	longestIntro = 200

	themed    = "theme"
	inherited = "inherit"
)

var choices = map[string]choice{
	settingTheme:  {theme("").Choices(), "clean"},
	settingRadius: {radius("").Choices(), "rounded"},
	settingFont:   {font("").Choices(), "system"},
	settingWidth:  {width("").Choices(), "medium"},
}

type (
	theme       string
	radius      string
	font        string
	width       string
	surface     string
	button      string
	buttonWidth string
	embedMode   string
)

func (theme) Choices() []string       { return []string{"clean", "soft", "dark", "outline"} }
func (radius) Choices() []string      { return []string{"sharp", "rounded", "pill"} }
func (font) Choices() []string        { return []string{"system", "serif", "rounded"} }
func (width) Choices() []string       { return []string{"narrow", "medium", "wide"} }
func (surface) Choices() []string     { return []string{"plain", "card"} }
func (button) Choices() []string      { return []string{"solid", "outline"} }
func (buttonWidth) Choices() []string { return []string{"auto", "full"} }
func (embedMode) Choices() []string   { return []string{themed, inherited} }

type appearance struct {
	Theme       *theme       `json:"theme,omitempty"`
	Accent      *string      `json:"accent,omitempty"`
	Radius      *radius      `json:"radius,omitempty"`
	Font        *font        `json:"font,omitempty"`
	Width       *width       `json:"width,omitempty"`
	Surface     *surface     `json:"surface,omitempty"`
	Button      *button      `json:"button,omitempty"`
	ButtonWidth *buttonWidth `json:"button_width,omitempty"`
	ShowTitle   *bool        `json:"show_title,omitempty"`
	ShowLogo    *bool        `json:"show_logo,omitempty"`
	Intro       *string      `json:"intro,omitempty"`
	EmbedMode   *embedMode   `json:"embed_mode,omitempty"`
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (a *appearance) tidy() *appearance {
	if a == nil {
		return nil
	}
	tidied := *a
	tidied.Intro, tidied.Accent = trimmed(a.Intro), trimmed(a.Accent)
	if tidied.Accent != nil {
		tidied.Accent = new(strings.ToLower(*tidied.Accent))
	}
	if tidied == (appearance{}) {
		return nil
	}
	return &tidied
}

func (a *appearance) check(problems *fault.Problems) {
	if a == nil {
		return
	}
	if a.Accent != nil && !hexColor.MatchString(*a.Accent) {
		problems.Check("appearance.accent", "must be a color like #2563eb")
	}
	if a.Intro != nil && utf8.RuneCountInString(*a.Intro) > longestIntro {
		problems.Check("appearance.intro", "must have at most 200 characters")
	}
}

type branding struct {
	accent  *string
	logo    *string
	theme   string
	radius  string
	font    string
	width   string
	useLogo bool
}

func usualBranding() branding {
	return branding{
		theme: choices[settingTheme].usual, radius: choices[settingRadius].usual, font: choices[settingFont].usual, width: choices[settingWidth].usual, useLogo: true,
	}
}

func brandingOf(ctx context.Context) (branding, error) {
	settings, err := module.SettingsOf(ctx, key)
	if err != nil {
		return usualBranding(), err
	}
	config, err := organization.Configuration(ctx)
	if err != nil {
		return usualBranding(), err
	}
	chosen := func(name string) string {
		written, _ := settings[name].(string)
		return choices[name].valid(written)
	}
	found := branding{logo: config.Profile.Logo, theme: chosen(settingTheme), radius: chosen(settingRadius), font: chosen(settingFont), width: chosen(settingWidth), useLogo: true}
	if wanted, written := settings[settingLogo].(bool); written {
		found.useLogo = wanted
	}
	if color := config.Profile.PrimaryColor; color != nil && hexColor.MatchString(*color) {
		found.accent = color
	}
	return found, nil
}

type placement int

const (
	hostedPage placement = iota
	scripted
	onSite
)

type look struct {
	theme, radius, font, width, surface, button, buttonWidth, mode string

	accent    string
	showTitle bool
	logo      *string
	intro     *string
}

func chosen[T ~string](own *T, otherwise string) string {
	if own != nil {
		return string(*own)
	}
	return otherwise
}

func resolve(own *appearance, brand *branding, logo string, place placement) *look {
	if own == nil {
		own = &appearance{}
	}
	mode, around := themed, "plain"
	switch place {
	case hostedPage:
		around = "card"
	case scripted:
		mode = chosen(own.EmbedMode, themed)
	case onSite:
		mode = chosen(own.EmbedMode, inherited)
	}
	accent := usualAccent
	if own.Accent != nil {
		accent = *own.Accent
	} else if brand.accent != nil {
		accent = *brand.accent
	}
	resolved := &look{
		theme: chosen(own.Theme, brand.theme), radius: chosen(own.Radius, brand.radius), font: chosen(own.Font, brand.font), width: chosen(own.Width, brand.width),
		surface: chosen(own.Surface, around), button: chosen(own.Button, "solid"), buttonWidth: chosen(own.ButtonWidth, "auto"),
		mode: mode, accent: accent, intro: own.Intro, showTitle: place == hostedPage,
	}
	if own.ShowTitle != nil {
		resolved.showTitle = *own.ShowTitle
	}
	if brand.logo != nil && own.wantsLogo(brand) {
		resolved.logo = &logo
	}
	return resolved
}

func (a *appearance) wantsLogo(brand *branding) bool {
	if a != nil && a.ShowLogo != nil {
		return *a.ShowLogo
	}
	return brand.useLogo
}

var (
	palettes = map[string]map[string]string{
		"clean":   {"page": "#f3f4f6", "surface": "#ffffff", "fg": "#111827", "muted": "#6b7280", "line": "#d1d5db", "field": "#ffffff"},
		"soft":    {"page": "#f6f1ea", "surface": "#fffdf9", "fg": "#2b2522", "muted": "#78706a", "line": "#e6ddd2", "field": "#ffffff"},
		"dark":    {"page": "#0b1120", "surface": "#111827", "fg": "#f3f4f6", "muted": "#9ca3af", "line": "#374151", "field": "#1f2937"},
		"outline": {"page": "#ffffff", "surface": "#ffffff", "fg": "#0f172a", "muted": "#475569", "line": "#0f172a", "field": "#ffffff"},
	}
	corners = map[string][2]string{"sharp": {"2px", "2px"}, "rounded": {"10px", "10px"}, "pill": {"14px", "999px"}}
	stacks  = map[string]string{
		"system":  "system-ui,-apple-system,'Segoe UI',Roboto,'Helvetica Neue',sans-serif",
		"serif":   "Georgia,'Times New Roman',Times,serif",
		"rounded": "ui-rounded,'SF Pro Rounded','Hiragino Maru Gothic ProN',Quicksand,Nunito,system-ui,sans-serif",
	}
	sizes = map[string]string{"narrow": "480px", "medium": "560px", "wide": "720px"}
)

func luminance(color string) float64 {
	total := 0.0
	for index, weight := range []float64{0.2126, 0.7152, 0.0722} {
		channel, _ := strconv.ParseUint(color[1+2*index:3+2*index], 16, 8)
		value := float64(channel) / 255
		if value <= 0.03928 {
			value /= 12.92
		} else {
			value = math.Pow((value+0.055)/1.055, 2.4)
		}
		total += weight * value
	}
	return total
}

func contrasting(color string) string {
	if hexColor.MatchString(color) && luminance(color) > 0.4 {
		return "#111827"
	}
	return "#ffffff"
}

func (l *look) variables() map[string]string {
	palette := palettes[l.theme]
	known := map[string]string{
		"--lf-accent": l.accent, "--lf-on-accent": contrasting(l.accent), "--lf-radius": corners[l.radius][0], "--lf-radius-btn": corners[l.radius][1],
		"--lf-width": sizes[l.width], "--lf-page": palette["page"],
	}
	if l.mode == themed {
		known["--lf-font"] = stacks[l.font]
		for _, name := range []string{"surface", "fg", "muted", "line", "field"} {
			known["--lf-"+name] = palette[name]
		}
	}
	return known
}

func (l *look) attributes() map[string]string {
	return map[string]string{
		"theme": l.theme, "radius": l.radius, "font": l.font, "width": l.width, "surface": l.surface,
		"button": l.button, "button-width": l.buttonWidth, "mode": l.mode,
	}
}

func (l *look) style() string {
	known := l.variables()
	var declared []string
	for _, name := range slices.Sorted(maps.Keys(known)) {
		declared = append(declared, name+":"+known[name])
	}
	return strings.Join(declared, ";")
}

func (l *look) markup() string {
	known := l.attributes()
	var written strings.Builder
	for _, name := range slices.Sorted(maps.Keys(known)) {
		written.WriteString(" data-" + name + `="` + known[name] + `"`)
	}
	return written.String()
}

type publicAppearance struct {
	Variables  map[string]string `json:"vars"`
	Attributes map[string]string `json:"attributes"`
	Title      *string           `json:"title"`
	Intro      *string           `json:"intro"`
	Logo       *string           `json:"logo_url"`
}

func (l *look) public(title string) publicAppearance {
	shown := publicAppearance{Variables: l.variables(), Attributes: l.attributes(), Intro: l.intro, Logo: l.logo}
	if l.showTitle {
		shown.Title = &title
	}
	return shown
}
