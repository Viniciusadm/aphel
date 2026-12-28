package site

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/mail"
	"aphel/organization"
	"aphel/tenant"
)

const (
	canInvite     access.Permission = "site.customers.invite"
	codeBadInvite                   = "site_invalid_invite"
	usualLocale                     = "pt-BR"
	inviteSummary                   = "Create a site customer account for an email when missing, link it to a person and email an invitation to set the password (valid 7 days): { email, name, person_id?, title?, message? } -> { customer_id, email, sent }"
)

type letter struct{ subject, body, footer string }

func invitationIn(locale string) letter {
	if strings.HasPrefix(locale, "pt") {
		return letter{
			"Seu acesso à área do cliente",
			"Você recebeu acesso à área do cliente. Use o link abaixo para criar sua senha e entrar. Ele vale por 7 dias.",
			"Se o link expirar, use \"Esqueci a senha\" na tela de entrada.",
		}
	}
	return letter{
		"Your access to the customer area",
		"You were given access to the customer area. Use the link below to create your password and sign in. It is valid for 7 days.",
		"If the link expires, use \"Forgot password\" on the sign-in page.",
	}
}

func escapeLetter(written string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(written)
}

func invited(ctx context.Context, email, name string) (*site.Customer, error) {
	known, err := accountOf(ctx, email)
	if err != nil {
		return nil, err
	}
	if known != nil {
		return &known.Customer, nil
	}
	customer, err := signUp(ctx, name, email, nil)
	var invalid *invalidSignUp
	switch {
	case errors.As(err, &invalid):
		return nil, fault.New(fault.Validation, codeBadInvite, "the "+invalid.field+" to invite is not valid")
	case errors.Is(err, errEmailTaken):
		known, err := accountOf(ctx, email)
		if err == nil && known == nil {
			err = errors.New("the invited customer vanished")
		}
		if err != nil {
			return nil, err
		}
		return &known.Customer, nil
	}
	return customer, err
}

func invite(ctx context.Context, wanted site.Invitation) (site.Invited, error) {
	var none site.Invited
	email := normalEmail(wanted.Email)
	if email == "" {
		return none, fault.New(fault.Validation, codeBadInvite, "the email to invite is not valid")
	}
	customer, err := invited(ctx, email, wanted.Name)
	if err != nil {
		return none, err
	}
	if person, valid := clock.ParseID(filled(wanted.PersonID)); valid {
		db, err := tenant.DB(ctx)
		if err == nil {
			err = linkPerson(ctx, db, customer.ID, person)
		}
		if err != nil {
			return none, err
		}
	}
	token, err := issueToken(ctx, customer.ID, inviting)
	if err != nil {
		return none, err
	}
	message, err := invitation(ctx, &wanted, email, token)
	if err != nil {
		return none, err
	}
	answer := site.Invited{CustomerID: customer.ID, Email: email, Sent: true}
	if err := mail.Send(ctx, *message); err != nil {
		slog.WarnContext(ctx, "could not send a customer invitation", "error", err)
		answer.Sent = false
	}
	return answer, nil
}

func invitation(ctx context.Context, wanted *site.Invitation, email, token string) (*mail.Message, error) {
	config, err := organization.Configuration(ctx)
	if err != nil {
		return nil, err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	locale, name := usualLocale, ""
	if profile != nil {
		locale, name = profile.Locale, profile.Name
	}
	paths, texts := accountPathsIn(locale), invitationIn(locale)
	link := strings.TrimRight(config.SiteBaseURL(), "/") + "/" + paths.root + "/" + paths.password + "/" + token
	if title := filled(wanted.Title); title != "" {
		texts.subject = title
	}
	introduction, paragraph := "", ""
	if message := filled(wanted.Message); message != "" {
		introduction, paragraph = message+"\n\n", "<p>"+escapeLetter(message)+"</p>"
	}
	return &mail.Message{
		To: email, Subject: texts.subject + " · " + name,
		Text: introduction + texts.body + "\n\n" + link + "\n\n" + texts.footer + "\n\n" + name,
		HTML: paragraph + "<p>" + escapeLetter(texts.body) + "</p><p><a href=\"" + escapeLetter(link) + "\">" + escapeLetter(link) + "</a></p><p>" +
			escapeLetter(texts.footer) + "</p><p>" + escapeLetter(name) + "</p>",
	}, nil
}
