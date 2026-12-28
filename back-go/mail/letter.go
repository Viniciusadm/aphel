package mail

import (
	"context"
	_ "embed"
	"strings"
	"text/template"

	"aphel/organization"
)

const (
	appToken = "{app}"
	iconSize = "192"
)

type Locale int

const (
	Portuguese Locale = iota
	English
)

func LocaleOf(tags ...*string) Locale {
	for _, tag := range tags {
		if tag == nil {
			continue
		}
		switch language, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(*tag)), "-"); language {
		case "pt":
			return Portuguese
		case "en":
			return English
		}
	}
	return Portuguese
}

func (l Locale) Pick(portuguese, english string) string {
	if l == English {
		return english
	}
	return portuguese
}

func (l Locale) Tag() string { return l.Pick("pt-BR", "en") }

func (l Locale) greeting(name string) string {
	hello := l.Pick("Olá", "Hi")
	switch name = strings.TrimSpace(name); {
	case name == "":
		return hello + ","
	case l == English:
		return hello + " " + name + ","
	}
	return hello + ", " + name + ","
}

type Brand struct {
	Product   string
	Color     string
	Logo      string
	signature *string
}

func BrandOf(ctx context.Context) (Brand, error) {
	settings, err := organization.Configuration(ctx)
	if err != nil {
		return Brand{}, err
	}
	profile := &settings.Profile
	brand := Brand{Product: profile.ProductName(), Color: profile.ThemeColor(), signature: profile.Texts.EmailSignature}
	base := strings.TrimRight(settings.BaseURL(), "/")
	switch {
	case profile.Logo != nil:
		brand.Logo = base + *organization.ImagePath("logo", profile.Logo)
	case profile.Icon != nil:
		brand.Logo = base + *organization.ImagePath("icon/"+iconSize, profile.Icon)
	}
	return brand, nil
}

func (b Brand) Apply(text string) string { return strings.ReplaceAll(text, appToken, b.Product) }

func (b Brand) Signature(locale Locale) string {
	if b.signature != nil {
		return *b.signature
	}
	return b.Apply(locale.Pick("— Equipe {app}", "— The {app} team"))
}

func (b Brand) Header() string {
	if b.Logo == "" {
		return ""
	}
	return `<p style="margin:0 0 24px"><img src="` + Escape(b.Logo) + `" alt="` + Escape(b.Product) + `" style="max-height:40px;max-width:200px"></p>`
}

type Letter struct {
	Name       string
	Subject    string
	Paragraphs []string
	Action     string
	Link       string
	Footer     string
}

var htmlEntities = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")

func Escape(text string) string { return htmlEntities.Replace(text) }

//go:embed letter.html
var letterSource string

var letterPage = template.Must(template.New("letter").Funcs(template.FuncMap{"escape": Escape}).Parse(strings.ReplaceAll(letterSource, "\n", "")))

type letterView struct {
	Letter
	Language, Header, Greeting, Color, Hint, Signature string
}

func Write(ctx context.Context, to string, locale Locale, letter Letter) (Message, error) {
	brand, err := BrandOf(ctx)
	if err != nil {
		return Message{}, err
	}
	paragraphs := make([]string, len(letter.Paragraphs))
	for index, paragraph := range letter.Paragraphs {
		paragraphs[index] = brand.Apply(paragraph)
	}
	letter.Paragraphs, letter.Subject, letter.Footer = paragraphs, brand.Apply(letter.Subject), brand.Apply(letter.Footer)
	view := letterView{
		Letter:    letter,
		Language:  locale.Tag(),
		Header:    brand.Header(),
		Greeting:  locale.greeting(letter.Name),
		Color:     brand.Color,
		Hint:      locale.Pick("Se o botão não funcionar, copie e cole este endereço no navegador:", "If the button does not work, copy and paste this address into your browser:"),
		Signature: brand.Signature(locale),
	}
	var page strings.Builder
	if err := letterPage.Execute(&page, view); err != nil {
		return Message{}, err
	}
	blocks := append([]string{view.Greeting}, paragraphs...)
	blocks = append(blocks, letter.Action+": "+letter.Link, letter.Footer, view.Signature)
	return Message{To: to, Subject: letter.Subject, HTML: page.String(), Text: strings.Join(blocks, "\n\n") + "\n"}, nil
}
