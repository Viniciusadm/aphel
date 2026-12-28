package site

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"aphel/change"
	"aphel/contracts/site"
	"aphel/limit"
	"aphel/mail"
)

const (
	tooManyAttempts    = "muitas tentativas em sequência; aguarde um pouco e tente novamente"
	largestAccountBody = 64 << 10
	longestNext        = 512
	unknownAddress     = "unknown"
	confirmed          = "yes"
)

var (
	accountPosts  = limit.Limiter{Scope: "site.account_per_address", Limit: 30, Window: time.Minute}
	loginAttempts = limit.Limiter{Scope: "site.login_per_email", Limit: 10, Window: 15 * time.Minute}
	viewTitles    = map[string]string{
		"login": "login_title", "signup": "signup_title", "forgot": "forgot_title", "reset": "reset_title", "magic": "magic_title", "home": "home_title",
	}
)

type view struct {
	name    string
	status  int
	error   any
	heading any
	values  object
}

func viewOf(name string) *view { return &view{name: name, status: http.StatusOK, values: object{}} }

type accountVisit struct {
	*visit
	site   object
	shown  any
	locale string
	prefix string
	links  []any
	paths  accountPaths
	texts  object
	fields map[string]string
	home   string
	login  string
}

func (a *accountVisit) message(key string) *view {
	shown := viewOf("message")
	shown.heading = textAt(a.texts, key)
	return shown
}

func (a *accountVisit) invalid(name, problem string, values object) *view {
	shown := viewOf(name)
	shown.status, shown.error, shown.values = http.StatusUnprocessableEntity, textAt(a.texts, problem), values
	return shown
}

func formFields(content []byte) map[string]string {
	fields := map[string]string{}
	for pair := range strings.SplitSeq(string(content), "&") {
		if key, value, _ := strings.Cut(pair, "="); pair != "" {
			fields[unescaped(key)] = unescaped(value)
		}
	}
	return fields
}

func sameOrigin(r *http.Request) bool {
	source := r.Header.Get("Origin")
	if source == "" {
		source = r.Referer()
	}
	_, rest, whole := strings.Cut(source, "://")
	host, _, _ := strings.Cut(rest, "/")
	return whole && r.Host != "" && asciiLower(host) == asciiLower(r.Host)
}

func (a *accountVisit) safeNext(written string) string {
	next := strings.TrimSpace(written)
	if strings.HasPrefix(next, a.prefix+"/") && !strings.HasPrefix(next, "//") && !strings.Contains(next, `\`) && len(next) <= longestNext {
		return next
	}
	return a.home
}

func (a *accountVisit) queryNext() string {
	next, _ := firstValue(a.r.URL.RawQuery, "next")
	return a.safeNext(next)
}

func (a *accountVisit) postedNext() string { return a.safeNext(a.fields["next"]) }

func (a *accountVisit) render(shown *view, next string) error {
	title := shown.heading
	if key := viewTitles[shown.name]; key != "" {
		title = textAt(a.texts, key)
	}
	template, err := a.runtime.environment.GetTemplate(accountTemplate)
	if err != nil {
		return a.unrendered(err)
	}
	html, err := template.RenderCtx(a.ctx, object{
		"site": a.site, "page": object{"owner": "", "title": title}, "customer": a.shown, "view": shown.name, "texts": a.texts,
		"urls": a.paths.addresses(a.prefix), "next": next, "values": shown.values, "notice": nil, "error": shown.error,
		"heading": shown.heading, "links": a.links,
	})
	if err != nil {
		return a.unrendered(err)
	}
	header := a.w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("Content-Security-Policy", a.runtime.securityPolicy(""))
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "same-origin")
	a.w.WriteHeader(shown.status)
	a.w.Write([]byte(html))
	return nil
}

func (a *accountVisit) unrendered(err error) error {
	slog.WarnContext(a.ctx, "could not render a site account page", "error", err)
	a.w.WriteHeader(http.StatusInternalServerError)
	return nil
}

func (a *accountVisit) redirect(location, cookie string) error {
	if cookie != "" {
		a.w.Header().Set("Set-Cookie", cookie)
	}
	seeOther(a.w, location)
	return nil
}

func (a *accountVisit) send(to, letter, path string) bool {
	texts, name := accountTexts(a.locale), textAt(a.site, "name")
	body, link := textAt(texts, "mail_"+letter+"_body"), originOf(a.config.SiteBaseURL())+path
	err := mail.Send(a.ctx, mail.Message{
		To: to, Subject: textAt(texts, "mail_"+letter+"_subject") + " · " + name,
		Text: body + "\n\n" + link + "\n\n" + name,
		HTML: "<p>" + escapeLetter(body) + `</p><p><a href="` + escapeLetter(link) + `">` + escapeLetter(link) + "</a></p><p>" + escapeLetter(name) + "</p>",
	})
	if err != nil {
		slog.WarnContext(a.ctx, "could not send a site account email", "error", err)
	}
	return err == nil
}

func (a *accountVisit) enter(customer, location string) error {
	agent := ""
	if known := a.r.UserAgent(); known != "" {
		agent = known
	}
	token, err := startSession(a.ctx, customer, change.From(a.ctx).IP, agent)
	if err != nil {
		return err
	}
	cookie, err := sessionCookieFor(a.ctx, token)
	if err != nil {
		return err
	}
	return a.redirect(location, cookie)
}

func (a *accountVisit) address() string {
	if ip := change.From(a.ctx).IP; ip != nil {
		return *ip
	}
	return unknownAddress
}

func (v *visit) account(known *siteContext) {
	locale := textAt(known.site, "locale")
	paths := accountPathsIn(locale)
	segments, inside := paths.segments(v.path)
	if !inside {
		v.fallback(known, http.StatusNotFound)
		return
	}
	content, err := io.ReadAll(http.MaxBytesReader(v.w, v.r.Body, largestAccountBody))
	if err != nil {
		v.w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	prefix := v.language.prefix()
	links := make([]any, len(v.runtime.accountLinks))
	for index, link := range v.runtime.accountLinks {
		links[index] = object{"label": link.item.LabelFor(locale), "url": prefix + link.path}
	}
	home := prefix + "/" + paths.root
	visited := &accountVisit{
		visit: v, site: known.site, shown: known.customer, locale: locale, prefix: prefix, links: links, paths: paths,
		texts: accountTexts(locale), fields: formFields(content), home: home, login: home + "/" + paths.login,
	}
	if err := visited.serve(segments); err != nil {
		slog.WarnContext(v.ctx, "site account request failed", "error", err)
		failed := visited.message("mail_failed")
		failed.status = http.StatusInternalServerError
		visited.render(failed, home)
	}
}

func (a *accountVisit) serve(segments []string) error {
	texts, err := signInTexts(a.ctx, a.locale)
	if err != nil {
		return err
	}
	a.texts = texts
	posting := a.r.Method == http.MethodPost
	if posting {
		if !sameOrigin(a.r) {
			refused := a.message("forbidden")
			refused.status = http.StatusForbidden
			return a.render(refused, a.home)
		}
		if accountPosts.Check(a.ctx, a.address(), tooManyAttempts) != nil {
			plainText(a.w, http.StatusTooManyRequests, tooManyAttempts)
			return nil
		}
	} else if !readable(a.r.Method) {
		a.w.WriteHeader(http.StatusMethodNotAllowed)
		return nil
	}
	if step := a.step(segments, posting); step != nil {
		return step()
	}
	notFound(a.w)
	return nil
}

func (a *accountVisit) step(segments []string, posting bool) func() error {
	pick := func(shown, posted func() error) func() error {
		if posting {
			return posted
		}
		return shown
	}
	if len(segments) == 0 {
		return pick(a.showHome, a.rename)
	}
	if len(segments) == 1 {
		switch segments[0] {
		case a.paths.login:
			return pick(a.showLogin, a.signIn)
		case a.paths.signup:
			return pick(func() error { return a.render(viewOf("signup"), a.queryNext()) }, a.register)
		case a.paths.logout:
			return pick(nil, a.signOut)
		case a.paths.password:
			return pick(func() error { return a.render(viewOf("forgot"), a.home) }, a.forgot)
		case a.paths.close:
			return pick(nil, a.closeAccount)
		}
		return nil
	}
	if len(segments) > 2 {
		return nil
	}
	token := segments[1]
	switch segments[0] {
	case a.paths.password:
		return pick(func() error { return a.showToken(token, "reset", a.home, resetting, inviting) }, func() error { return a.reset(token) })
	case a.paths.link:
		return pick(func() error { return a.showToken(token, "magic", a.queryNext(), magic) }, func() error { return a.followLink(token) })
	case a.paths.verify:
		return pick(func() error { return a.verify(token) }, nil)
	}
	return nil
}

func (a *accountVisit) showHome() error {
	if a.customer == nil {
		return a.redirect(a.login+"?next="+formEncoded(a.home), "")
	}
	return a.render(viewOf("home"), a.home)
}

func (a *accountVisit) rename() error {
	if a.customer == nil {
		return a.redirect(a.login, "")
	}
	if err := renameCustomer(a.ctx, a.customer, a.fields["name"]); err != nil {
		return err
	}
	return a.redirect(a.home, "")
}

func (a *accountVisit) showLogin() error {
	if a.customer != nil {
		return a.redirect(a.queryNext(), "")
	}
	return a.render(viewOf("login"), a.queryNext())
}

func (a *accountVisit) signIn() error {
	email := strings.TrimSpace(a.fields["email"])
	if a.fields["mode"] == "link" {
		path := a.home + "/" + a.paths.link + "/"
		return a.mailToken(email, "link_sent", "link", magic, path, "?next="+formEncoded(a.postedNext()), a.postedNext())
	}
	identity, err := identifyAccount(a.ctx, email)
	if err != nil {
		return err
	}
	key := asciiLower(email)
	if identity != nil {
		key = identity.Key
	}
	if loginAttempts.Check(a.ctx, key, tooManyAttempts) != nil {
		plainText(a.w, http.StatusTooManyRequests, tooManyAttempts)
		return nil
	}
	var customer *site.Customer
	if identity != nil {
		customer, err = authenticateAny(a.ctx, identity.PersonIDs, a.fields["password"])
	} else {
		customer, err = authenticate(a.ctx, email, a.fields["password"])
	}
	if err != nil {
		return err
	}
	if customer == nil {
		return a.render(a.invalid("login", "invalid_login", object{"email": email}), a.postedNext())
	}
	linkToPerson(a.ctx, customer.ID)
	return a.enter(customer.ID, a.postedNext())
}

func (a *accountVisit) mailToken(written, notice, letter string, purpose tokenPurpose, path, suffix, next string) error {
	shown := a.message(notice)
	if email := normalEmail(written); email != "" {
		known, err := accountOf(a.ctx, email)
		if err != nil {
			return err
		}
		if known != nil {
			token, err := issueToken(a.ctx, known.ID, purpose)
			if err != nil {
				return err
			}
			if !a.send(known.Email, letter, path+token+suffix) {
				shown = a.message("mail_failed")
			}
		}
	}
	return a.render(shown, next)
}

func (a *accountVisit) register() error {
	name, email, password := a.fields["name"], strings.TrimSpace(a.fields["email"]), a.fields["password"]
	customer, err := signUp(a.ctx, name, email, &password)
	var wrong *invalidSignUp
	problem := ""
	switch {
	case errors.Is(err, errEmailTaken):
		problem = "email_taken"
	case errors.As(err, &wrong):
		problem = "invalid_" + wrong.field
	case err != nil:
		return err
	}
	if problem != "" {
		return a.render(a.invalid("signup", problem, object{"name": name, "email": email}), a.postedNext())
	}
	token, err := issueToken(a.ctx, customer.ID, verifying)
	if err != nil {
		return err
	}
	a.send(customer.Email, "verify", a.home+"/"+a.paths.verify+"/"+token)
	return a.enter(customer.ID, a.postedNext())
}

func (a *accountVisit) signOut() error {
	if token := cookieIn(a.r, sessionCookie); token != "" {
		if err := endSession(a.ctx, token); err != nil {
			return err
		}
	}
	return a.redirect(a.prefix+"/", endedSession)
}

func (a *accountVisit) forgot() error {
	return a.mailToken(a.fields["email"], "reset_sent", "reset", resetting, a.home+"/"+a.paths.password+"/", "", a.home)
}

func (a *accountVisit) showToken(token, name, next string, purposes ...tokenPurpose) error {
	valid, err := redeemable(a.ctx, token, purposes...)
	if err != nil {
		return err
	}
	if !valid {
		return a.render(a.message("invalid_token"), next)
	}
	return a.render(viewOf(name), next)
}

func (a *accountVisit) reset(token string) error {
	password := a.fields["password"]
	if !validPassword(password) {
		return a.render(a.invalid("reset", "invalid_password", object{}), a.home)
	}
	customer, err := redeem(a.ctx, token, resetting, inviting)
	if err != nil {
		return err
	}
	if customer == "" {
		return a.render(a.message("invalid_token"), a.home)
	}
	if err := setPassword(a.ctx, customer, password); err != nil {
		return err
	}
	return a.enterVerified(customer, a.home)
}

func (a *accountVisit) enterVerified(customer, location string) error {
	if err := markVerified(a.ctx, customer); err != nil {
		return err
	}
	linkToPerson(a.ctx, customer)
	return a.enter(customer, location)
}

func (a *accountVisit) followLink(token string) error {
	customer, err := redeem(a.ctx, token, magic)
	if err != nil {
		return err
	}
	if customer == "" {
		return a.render(a.message("invalid_token"), a.home)
	}
	return a.enterVerified(customer, a.postedNext())
}

func (a *accountVisit) verify(token string) error {
	customer, err := redeem(a.ctx, token, verifying)
	if err != nil {
		return err
	}
	if customer == "" {
		return a.render(a.message("invalid_token"), a.home)
	}
	if err := markVerified(a.ctx, customer); err != nil {
		return err
	}
	linkToPerson(a.ctx, customer)
	return a.render(a.message("verified"), a.home)
}

func (a *accountVisit) closeAccount() error {
	if a.customer == nil {
		return a.redirect(a.login, "")
	}
	if a.fields["confirm"] != confirmed {
		return a.redirect(a.home, "")
	}
	if _, err := closeCustomer(asCustomer(a.ctx, a.customer.ID), a.customer.ID); err != nil {
		return err
	}
	a.w.Header().Set("Set-Cookie", endedSession)
	return a.render(a.message("closed"), a.home)
}
