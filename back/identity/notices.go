package identity

import (
	"context"
	"strings"
	"time"
	_ "time/tzdata"

	"aphel/clock"
	"aphel/fault"
	"aphel/jobs"
	"aphel/mail"
	"aphel/organization"
)

const NoticeJob = "security.email"

type EmailChange struct {
	Previous string `json:"previous_email"`
	New      string `json:"new_email"`
}

type notice struct {
	Kind       string        `json:"kind"`
	UserID     string        `json:"user_id"`
	IP         *string       `json:"ip"`
	Agent      *string       `json:"user_agent"`
	OccurredAt clock.Instant `json:"occurred_at"`
	Email      *EmailChange  `json:"email_change,omitempty"`
}

func (e SecurityEvent) notice() string {
	switch e.Kind {
	case passwordChanged, twoFactorEnabled, twoFactorDisabled:
		return e.Kind
	case emailChanged:
		if e.NewEmail != nil {
			return e.Kind
		}
	}
	return ""
}

func SendNotice(ctx context.Context, job jobs.Reserved) error {
	var written notice
	if err := job.Read(&written); err != nil {
		return err
	}
	user, err := findUser(ctx, written.UserID)
	if err != nil || user == nil || !user.Active() || written.Kind == emailChanged && written.Email == nil {
		return err
	}
	settings, err := organization.Configuration(ctx)
	if err != nil {
		return err
	}
	locale := mail.LocaleOf(user.Locale)
	letter, err := written.letter(user, settings.AppLink(securityPath), locale)
	if err != nil {
		return err
	}
	to := user.Email
	if written.Email != nil {
		to = written.Email.Previous
	}
	message, err := mail.Write(ctx, to, locale, letter)
	if err != nil {
		return err
	}
	if err := mail.Send(ctx, message); !fault.Is(err, mail.CodeNotConfigured) {
		return err
	}
	return nil
}

func (n notice) letter(user *User, link string, locale mail.Locale) (mail.Letter, error) {
	text, known := noticeTexts[n.Kind]
	if !known {
		return mail.Letter{}, fault.Newf(fault.Validation, "", "invalid security notice: unknown kind %q", n.Kind)
	}
	pick := func(versions [2]string) string { return locale.Pick(versions[0], versions[1]) }
	opening := pick(text.opening)
	if n.Email != nil {
		opening = strings.ReplaceAll(opening, "{email}", n.Email.New)
	}
	return mail.Letter{
		Name:       user.DisplayName,
		Subject:    pick(text.subject),
		Paragraphs: []string{opening, n.circumstances(user.Timezone, locale), pick(text.closing)},
		Action:     locale.Pick("Revisar a segurança da conta", "Review account security"),
		Link:       link,
		Footer: locale.Pick("Este é um aviso automático de segurança do {app} e não pode ser desativado.",
			"This is an automatic {app} security notice and cannot be turned off."),
	}, nil
}

func (n notice) circumstances(timezone *string, locale mail.Locale) string {
	place := saoPaulo
	if timezone != nil && *timezone != "" {
		if found, err := time.LoadLocation(*timezone); err == nil {
			place = found
		}
	}
	moment := n.OccurredAt.In(place).Format(locale.Pick("02/01/2006 às 15:04 (MST)", "Jan 2, 2006 at 15:04 (MST)"))
	device, address := DescribeDevice(n.Agent), locale.Pick("desconhecido", "unknown")
	label := device.Label()
	if device.Browser == "" && device.System == "" {
		label = locale.Pick(label, "Unknown device")
	}
	if n.IP != nil {
		address = *n.IP
	}
	return locale.Pick("Quando: ", "When: ") + moment + locale.Pick(". Dispositivo: ", ". Device: ") + label + ". IP: " + address + "."
}
