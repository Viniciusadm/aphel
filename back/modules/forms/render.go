package forms

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"aphel/clock"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/payload"
)

const (
	usualSuccess = "Obrigado! Recebemos seus dados."
	usualSubmit  = "Enviar"
)

var (
	//go:embed assets/form.css
	formStyle string
	//go:embed assets/page.js
	pageScript string
	//go:embed assets/phone.js
	phoneScript string
	//go:embed assets/embed.js
	embedScript string

	escaping = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")
	inScript = strings.NewReplacer("<", `\u003c`, ">", `\u003e`)
)

func escape(text string) string { return escaping.Replace(text) }

func pageScriptHash() string {
	sum := sha256.Sum256([]byte(pageScript))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

type pageState struct {
	values  map[string]any
	errors  []fault.Violation
	message *string
	success bool
}

func typed(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case json.Number:
		return value.String()
	}
	return ""
}

func ticked(value any) bool {
	flag, _ := value.(bool)
	return flag || typed(value) != "" && !isNumber(value)
}

func isNumber(value any) bool {
	_, number := value.(json.Number)
	return number
}

func (l *look) head(name string) string {
	var head strings.Builder
	if l.logo != nil {
		head.WriteString(`<img class="aphel-lf-logo" src="` + escape(*l.logo) + `" alt="">`)
	}
	if l.showTitle {
		head.WriteString(`<h1 class="aphel-lf-title">` + escape(name) + "</h1>")
	}
	if l.intro != nil {
		head.WriteString(`<p class="aphel-lf-intro">` + escape(*l.intro) + "</p>")
	}
	if head.Len() == 0 {
		return ""
	}
	return `<div class="aphel-lf-head">` + head.String() + "</div>"
}

func document(title string, shown *look, inner string) string {
	return `<!doctype html><html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="robots" content="noindex"><title>` +
		escape(title) + "</title><style>" + formStyle + `</style></head><body class="aphel-lf-page" style="` + escape(shown.style()) + `"><main class="aphel-lf"` +
		shown.markup() + ">" + inner + "</main><script>" + pageScript + "</script></body></html>"
}

func unavailablePage() string {
	brand := usualBranding()
	return document("Formulário indisponível", resolve(nil, &brand, "", hostedPage), `<p class="aphel-lf-alert">Este formulário não está disponível.</p>`)
}

func (f *form) page(state *pageState, brand *branding) string {
	shown := resolve(f.Definition.Appearance, brand, f.path("/logo"), hostedPage)
	inner := f.markup(state)
	if !state.success {
		inner = shown.head(f.Name) + inner
	}
	return document(f.Name, shown, inner)
}

func (f *form) onSite(brand *branding) string {
	shown, id := resolve(f.Definition.Appearance, brand, f.path("/logo"), onSite), escape(f.PublicID)
	return `<div class="site-form aphel-lf" data-aphel-form="` + id + `" data-lf="` + id + `"` + shown.markup() + ` style="` + escape(shown.style()) + `">` +
		shown.head(f.Name) + f.markup(&pageState{}) + `</div><script src="` + escape(f.path("/embed.js")) + `" defer></script>`
}

func (f *form) markup(state *pageState) string {
	known := &f.Definition
	if state.success {
		return `<div class="aphel-lf-success" role="status"><span class="aphel-lf-success-icon" aria-hidden="true"></span><p class="aphel-lf-success-text">` +
			escape(textOr(known.SuccessMessage, usualSuccess)) + "</p></div>"
	}
	var body strings.Builder
	if state.message != nil {
		body.WriteString(`<p class="aphel-lf-alert" role="alert">` + escape(*state.message) + "</p>")
	}
	target := ""
	if known.RedirectURL != nil {
		target = ` target="_top"`
	}
	body.WriteString(`<form class="aphel-lf-form" method="post" action="` + escape(f.path("/submissions")) + `" accept-charset="UTF-8"` + target + ">")
	for index := range known.Fields {
		body.WriteString(known.Fields[index].markup(state))
	}
	body.WriteString(`<div class="aphel-lf-hp" aria-hidden="true"><label for="` + honeypot + `">Não preencha este campo</label><input type="text" id="` + honeypot +
		`" name="` + honeypot + `" tabindex="-1" autocomplete="off"></div><button type="submit" class="aphel-lf-submit">` +
		escape(textOr(known.SubmitLabel, usualSubmit)) + "</button></form>")
	return body.String()
}

func (f *formField) markup(state *pageState) string {
	id, name, label, tail := "f-"+f.Key, escape(f.Key), escape(f.Label), ""
	if f.Required {
		label, tail = label+` <span class="aphel-lf-req" aria-hidden="true">*</span>`, " required"
	}
	place := slices.IndexFunc(state.errors, func(known fault.Violation) bool { return known.Field == f.Key })
	if place >= 0 {
		tail += ` aria-invalid="true" aria-describedby="` + id + `-error"`
	}
	hint := ""
	if f.Placeholder != nil {
		hint = ` placeholder="` + escape(*f.Placeholder) + `"`
	}
	value, limit := typed(state.values[f.Key]), ` maxlength="`+strconv.Itoa(f.Kind.longest())+`"`
	identity := ` id="` + id + `" name="` + name + `"`
	labelled := `<label for="` + id + `">` + label + "</label>"
	var body strings.Builder
	body.WriteString(`<div class="aphel-lf-field">`)
	switch f.Kind {
	case checkboxField:
		mark := ""
		if ticked(state.values[f.Key]) {
			mark = " checked"
		}
		body.WriteString(`<label class="aphel-lf-check" for="` + id + `"><input type="checkbox"` + identity + ` value="on"` + mark + tail + "> <span>" + label + "</span></label>")
	case areaField:
		body.WriteString(labelled + "<textarea" + identity + limit + hint + tail + ">" + escape(value) + "</textarea>")
	case selectField:
		body.WriteString(labelled + "<select" + identity + tail + ">" + f.optionMarkup(value) + "</select>")
	default:
		kind, complete := f.Kind.input()
		body.WriteString(labelled + `<input type="` + kind + `"` + identity + ` value="` + escape(value) + `"` + limit + complete + hint + tail + ">")
	}
	if place >= 0 {
		body.WriteString(`<div class="aphel-lf-error" id="` + id + `-error">` + escape(state.errors[place].Message) + "</div>")
	}
	return body.String() + "</div>"
}

func (k fieldKind) input() (kind, complete string) {
	switch k {
	case emailField:
		return "email", ` autocomplete="email"`
	case phoneField:
		return "tel", ` autocomplete="tel"`
	}
	return "text", ""
}

func (f *formField) optionMarkup(current string) string {
	options := `<option value="">` + escape(textOr(f.Placeholder, "Selecione")) + "</option>"
	for _, known := range f.Options {
		mark := ""
		if known.Value == current {
			mark = " selected"
		}
		options += `<option value="` + escape(known.Value) + `"` + mark + ">" + escape(known.Label) + "</option>"
	}
	return options
}

func (f *form) script() (string, error) {
	config, err := payload.Encode(map[string]string{
		"publicId":           f.PublicID,
		"definitionPath":     f.path(""),
		"style":              formStyle,
		"successMessage":     usualSuccess,
		"failureMessage":     "Não foi possível enviar. Tente novamente.",
		"unavailableMessage": "Formulário indisponível.",
	})
	if err != nil {
		return "", err
	}
	script := strings.ReplaceAll(embedScript, "__PHONE_MASK__", phoneScript)
	return strings.ReplaceAll(script, "__APHEL_CONFIG__", inScript.Replace(string(config))), nil
}

func embedOptions(ctx context.Context) ([]site.EmbedOption, error) {
	found, err := activeForms(ctx)
	options := make([]site.EmbedOption, len(found))
	for index := range found {
		options[index] = site.EmbedOption{Key: found[index].ID, Label: found[index].Name}
	}
	return options, err
}

func embedded(ctx context.Context, written string, _ site.EmbedPlace) (*site.Embedded, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, nil
	}
	found, err := plainForm(ctx, id)
	if err != nil || found == nil || !found.Active {
		return nil, err
	}
	brand, _ := brandingOf(ctx)
	return &site.Embedded{HTML: found.onSite(&brand)}, nil
}
