package forms

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
	"aphel/limit"
	"aphel/organization"
)

const (
	codeOrigin    = "lead_form_origin_not_allowed"
	formMedia     = "application/x-www-form-urlencoded"
	keepBriefly   = "public, max-age=300"
	longestOrigin = 255
	tooMany       = "muitas tentativas em sequência; aguarde um pouco e tente novamente"
)

var (
	views             = limit.Limiter{Scope: "forms.views", Limit: 120, Window: time.Minute}
	submitsPerAddress = limit.Limiter{Scope: "forms.submits_per_address", Limit: 5, Window: time.Minute}
	submitsPerForm    = limit.Limiter{Scope: "forms.submits_per_form", Limit: 300, Window: time.Hour}
	logoTypes         = []string{"image/png", "image/jpeg", "image/webp", "image/gif"}
)

func publicRoutes(r *httpapi.Group) {
	open := func(method, suffix string, handler httpapi.Handler) {
		r.Open(method, "/public/forms/forms/{public_id}"+suffix, func(w http.ResponseWriter, r *http.Request) error {
			return handler(w, r.WithContext(access.With(r.Context(), access.System())))
		})
	}
	open(http.MethodGet, "", answerDefinition)
	open(http.MethodGet, "/page", answerPage)
	open(http.MethodGet, "/embed.js", answerScript)
	open(http.MethodPost, "/submissions", answerSubmission)
	open(http.MethodGet, "/logo", answerLogo)
}

func addressOf(ctx context.Context) string { return textOr(change.From(ctx).IP, "unknown") }

func viewed(ctx context.Context) error { return views.Check(ctx, "view:"+addressOf(ctx), tooMany) }

func (f *form) requireOrigin(r *http.Request) error {
	allowed, written := f.Definition.Origins, r.Header.Get("Origin")
	if len(allowed) == 0 || len(r.Header.Values("Origin")) == 0 {
		return nil
	}
	if origin, valid := originOf(written); valid {
		if slices.Contains(allowed, origin) {
			return nil
		}
		config, err := organization.Configuration(r.Context())
		if err != nil {
			return err
		}
		if own, valid := originOf(siteOf(config.BaseURL())); valid && own == origin {
			return nil
		}
		if _, host, _ := strings.Cut(origin, "://"); strings.EqualFold(host, r.Host) {
			return nil
		}
	}
	return fault.New(fault.Forbidden, codeOrigin, "este formulário não aceita envios a partir deste site")
}

func siteOf(address string) string {
	scheme, rest, _ := strings.Cut(address, "://")
	if at := strings.IndexAny(rest, "/?#"); at >= 0 {
		rest = rest[:at]
	}
	return scheme + "://" + rest
}

func (f *form) ancestors() string {
	if len(f.Definition.Origins) == 0 {
		return "*"
	}
	return "'self' " + strings.Join(f.Definition.Origins, " ")
}

func writePage(w http.ResponseWriter, status int, page, ancestors string) error {
	header := w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'self'; script-src "+pageScriptHash()+
		"; base-uri 'none'; frame-ancestors "+ancestors)
	w.WriteHeader(status)
	_, err := io.WriteString(w, page)
	return err
}

type publicField struct {
	Key         string    `json:"key"`
	Label       string    `json:"label"`
	Kind        fieldKind `json:"kind"`
	Required    bool      `json:"required"`
	Placeholder *string   `json:"placeholder"`
	Options     []option  `json:"options"`
	Longest     int       `json:"max_length"`
}

type publicDefinition struct {
	PublicID       string           `json:"public_id"`
	Name           string           `json:"name"`
	Fields         []publicField    `json:"fields"`
	SubmitLabel    *string          `json:"submit_label"`
	SuccessMessage *string          `json:"success_message"`
	RedirectURL    *string          `json:"redirect_url"`
	Honeypot       string           `json:"honeypot_field"`
	SubmitPath     string           `json:"submit_path"`
	Appearance     publicAppearance `json:"appearance"`
}

func answerDefinition(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	if err := viewed(ctx); err != nil {
		return err
	}
	found, err := publishedForm(ctx, r.PathValue("public_id"))
	if err != nil {
		return err
	}
	if err := found.requireOrigin(r); err != nil {
		return err
	}
	brand, err := brandingOf(ctx)
	if err != nil {
		return err
	}
	known := &found.Definition
	shown := publicDefinition{
		PublicID: found.PublicID, Name: found.Name, Fields: make([]publicField, len(known.Fields)), SubmitLabel: known.SubmitLabel,
		SuccessMessage: known.SuccessMessage, RedirectURL: known.RedirectURL, Honeypot: honeypot, SubmitPath: found.path("/submissions"),
		Appearance: resolve(known.Appearance, &brand, found.path("/logo"), scripted).public(found.Name),
	}
	for index, field := range known.Fields {
		shown.Fields[index] = publicField{field.Key, field.Label, field.Kind, field.Required, field.Placeholder, field.Options, field.Kind.longest()}
	}
	return httpapi.Answer(w, http.StatusOK, shown)
}

func answerPage(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	err := viewed(ctx)
	var found *form
	if err == nil {
		found, err = publishedForm(ctx, r.PathValue("public_id"))
	}
	if err != nil {
		return writePage(w, fault.From(err).Status(), unavailablePage(), "*")
	}
	brand, _ := brandingOf(ctx)
	return writePage(w, http.StatusOK, found.page(&pageState{}, &brand), found.ancestors())
}

func answerScript(w http.ResponseWriter, r *http.Request) error {
	if err := viewed(r.Context()); err != nil {
		return err
	}
	found, err := publishedForm(r.Context(), r.PathValue("public_id"))
	if err != nil {
		return err
	}
	script, err := found.script()
	if err != nil {
		return err
	}
	header := w.Header()
	header.Set("Content-Type", "application/javascript; charset=utf-8")
	header.Set("Cache-Control", keepBriefly)
	header.Set("X-Content-Type-Options", "nosniff")
	_, err = io.WriteString(w, script)
	return err
}

func answerLogo(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	if err := viewed(ctx); err != nil {
		return err
	}
	found, err := publishedForm(ctx, r.PathValue("public_id"))
	if err != nil {
		return err
	}
	brand, err := brandingOf(ctx)
	if err != nil {
		return err
	}
	if brand.logo == nil || !found.Definition.Appearance.wantsLogo(&brand) {
		w.WriteHeader(http.StatusNotFound)
		return nil
	}
	file, err := files.Readable(ctx, *brand.logo)
	if err != nil {
		return err
	}
	if !slices.Contains(logoTypes, file.Type) {
		w.WriteHeader(http.StatusNotFound)
		return nil
	}
	content, err := file.Open(ctx)
	if err != nil {
		return err
	}
	defer content.Close()
	w.Header().Set("Cache-Control", keepBriefly)
	files.Stream(w, r, file.Type, file.Size, content)
	return nil
}

func (f *form) process(r *http.Request, body []byte) (values map[string]any, err error) {
	ctx := r.Context()
	if err := submitsPerForm.Check(ctx, "submit_form:"+f.PublicID, tooMany); err != nil {
		return nil, err
	}
	if err := f.requireOrigin(r); err != nil {
		return nil, err
	}
	written, err := parsed(r.Header.Get("Content-Type"), body)
	if err != nil {
		return nil, err
	}
	row := &submission{
		ID: clock.NewID(), FormID: f.ID, Data: f.Definition.stored(written), IP: change.From(ctx).IP, CreatedAt: clock.Moment{Time: clock.Now()},
	}
	if origins := r.Header.Values("Origin"); len(origins) > 0 {
		row.Origin = new(cut(origins[0], longestOrigin))
	}
	if trap := trapped(written); trap != nil {
		data := f.Definition.stored(written)
		data[honeypot] = *trap
		row.Status, row.Data = spam, data
		return nil, keepSubmission(ctx, row)
	}
	accepted, problems := f.Definition.values(written)
	if err := coded(codeSubmission, reviseFields, problems); err != nil {
		return written, err
	}
	return written, f.accept(ctx, row, accepted)
}

func submitted(r *http.Request, body []byte) (found *form, values map[string]any, err error) {
	id := r.PathValue("public_id")
	if err := submitsPerAddress.Check(r.Context(), "submit:"+id+":"+addressOf(r.Context()), tooMany); err != nil {
		return nil, nil, err
	}
	if found, err = publishedForm(r.Context(), id); err != nil {
		return nil, nil, err
	}
	values, err = found.process(r, body)
	return found, values, err
}

func wantsPage(r *http.Request) bool {
	return strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), formMedia) && strings.Contains(r.Header.Get("Accept"), "text/html")
}

func answerSubmission(w http.ResponseWriter, r *http.Request) error {
	body, err := httpapi.ReadAll(w, r, httpapi.LargestBody)
	if err != nil {
		return err
	}
	found, values, err := submitted(r, body)
	if !wantsPage(r) {
		if err != nil {
			return err
		}
		return httpapi.Answer(w, http.StatusOK, map[string]any{
			"status": accepted, "success_message": found.Definition.SuccessMessage, "redirect_url": found.Definition.RedirectURL,
		})
	}
	if found == nil {
		return writePage(w, fault.From(err).Status(), unavailablePage(), "*")
	}
	if err == nil && found.Definition.RedirectURL != nil {
		w.Header().Set("Location", *found.Definition.RedirectURL)
		w.WriteHeader(http.StatusSeeOther)
		return nil
	}
	status, state := http.StatusOK, &pageState{success: true}
	if err != nil {
		refused := fault.From(err)
		status, state = refused.Status(), &pageState{values: values, errors: refused.Fields, message: new(refused.Public())}
		if status == http.StatusInternalServerError {
			state.message = new("Não foi possível enviar agora. Tente novamente em instantes.")
		}
	}
	brand, _ := brandingOf(r.Context())
	return writePage(w, status, found.page(state, &brand), found.ancestors())
}
