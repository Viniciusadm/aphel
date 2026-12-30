package booking

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/jobs"
	"aphel/mail"
	"aphel/module"
	"aphel/organization"
)

const (
	emailJob = "booking.booking_email"

	toGuest = "guest"
	toHost  = "host"

	wasBooked      = "booked"
	wasRescheduled = "rescheduled"
	wasCanceled    = "canceled"
)

type letterJob struct {
	BookingID string `json:"booking_id"`
	Kind      string `json:"kind"`
	Recipient string `json:"recipient"`
}

type letter struct {
	*booking
	meeting      *meetingType
	hostedBy     *host
	happened     string
	toHost       bool
	organization string
	manageURL    string
	bookURL      string
	now          time.Time
	locale       mail.Locale
	zone         *time.Location
}

var headlines = map[string][4]string{
	wasBooked:      {"Reunião confirmada", "Meeting confirmed", "A reunião está confirmada.", "The meeting is confirmed."},
	wasRescheduled: {"Reunião remarcada", "Meeting rescheduled", "A reunião foi remarcada.", "The meeting was rescheduled."},
	wasCanceled:    {"Reunião cancelada", "Meeting canceled", "A reunião foi cancelada.", "The meeting was canceled."},
}

func sendLetter(ctx context.Context, job jobs.Reserved) error {
	var wanted letterJob
	if err := job.Read(&wanted); err != nil {
		return err
	}
	id, valid := clock.ParseID(wanted.BookingID)
	if !valid {
		return fault.New(fault.Validation, "", "invalid booking id")
	}
	if _, known := headlines[wanted.Kind]; !known {
		return fault.New(fault.Validation, "", "invalid booking e-mail kind")
	}
	if wanted.Recipient != toGuest && wanted.Recipient != toHost {
		return fault.New(fault.Validation, "", "invalid booking e-mail recipient")
	}
	ctx = access.With(ctx, access.System())
	written, err := letterOf(ctx, id, wanted.Kind, wanted.Recipient == toHost)
	if err != nil || written == nil {
		return err
	}
	return mail.Send(ctx, written.message())
}

func letterOf(ctx context.Context, id, happened string, forHost bool) (*letter, error) {
	known, err := findBooking(ctx, id, everyone())
	if fault.Is(err, codeBookingNotFound) {
		return nil, nil
	}
	if err != nil || happened != wasCanceled && known.Status != confirmed {
		return nil, err
	}
	meeting, err := findType(ctx, "id", known.TypeID, everyone())
	if err != nil || meeting == nil {
		return nil, err
	}
	hosted, err := findHost(ctx, known.HostID)
	if err != nil || !hosted.active {
		return nil, err
	}
	signs, err := ownSigner(ctx)
	if err != nil {
		return nil, err
	}
	base, name, err := publicRoot(ctx)
	if err != nil {
		return nil, err
	}
	written := &letter{
		booking: known, meeting: meeting, hostedBy: hosted, happened: happened, toHost: forHost, organization: name,
		manageURL: base + managePath + signs.token(known.ID), bookURL: base + "/book/" + meeting.Slug, now: clock.Now(), zone: hosted.agenda.zone,
	}
	if forHost {
		written.locale = mail.LocaleOf(hosted.locale)
		return written, nil
	}
	written.locale = mail.LocaleOf(known.GuestLocale)
	if zone := zoneOf(known.GuestZone); zone != nil {
		written.zone = zone
	}
	return written, nil
}

func publicRoot(ctx context.Context) (base, name string, err error) {
	config, err := organization.Configuration(ctx)
	if err != nil {
		return "", "", err
	}
	app, err := module.From(ctx)
	if err != nil {
		return "", "", err
	}
	state, err := app.State(ctx)
	if err != nil {
		return "", "", err
	}
	base = config.AppBaseURL()
	if state.Enabled(site.Key) {
		base = config.SiteBaseURL()
	}
	return strings.TrimRight(base, "/"), config.Profile.Name, nil
}

func (l *letter) when() string {
	start, end := l.StartsAt.In(l.zone), l.EndsAt.In(l.zone)
	return fmt.Sprintf("%s, %s–%s (%s)", start.Format(l.locale.Pick("02/01/2006", "Jan 2, 2006")), start.Format("15:04"), end.Format("15:04"), l.zone)
}

func (l *letter) place() string {
	label := l.locale.Pick("Local", "Location")
	switch l.meeting.Location {
	case video:
		label = l.locale.Pick("Link da reunião", "Meeting link")
	case address:
		label = l.locale.Pick("Endereço", "Address")
	case phone:
		label = l.locale.Pick("Telefone", "Phone")
	}
	return label + ": " + *l.meeting.Place
}

func (l *letter) lines() []string {
	other := l.hostedBy.name
	if l.toHost {
		other = l.GuestName + " <" + l.GuestEmail + ">"
	}
	texts := headlines[l.happened]
	lines := []string{
		l.locale.Pick(texts[2], texts[3]), l.locale.Pick("Reunião", "Meeting") + ": " + l.meeting.Name, l.locale.Pick("Quando", "When") + ": " + l.when(),
		l.locale.Pick("Com", "With") + ": " + other,
	}
	if l.happened != wasCanceled && l.meeting.Place != nil {
		lines = append(lines, l.place())
	}
	if l.happened == wasCanceled && l.CancelReason != nil {
		lines = append(lines, l.locale.Pick("Motivo", "Reason")+": "+*l.CancelReason)
	}
	if l.toHost {
		lines = append(lines, l.meeting.answered(l.booking)...)
	}
	return lines
}

func (l *letter) action() (label, link string) {
	switch {
	case l.toHost:
		return "", ""
	case l.happened == wasCanceled:
		return l.locale.Pick("Agendar outro horário", "Book another time"), l.bookURL
	}
	return l.locale.Pick("Remarcar ou cancelar", "Reschedule or cancel"), l.manageURL
}

func (l *letter) html(greeting string, lines []string) string {
	var body strings.Builder
	fmt.Fprintf(&body, `<!doctype html><html lang="%s"><body style="margin:0;padding:24px;background:#f4f4f5;font-family:Arial,Helvetica,sans-serif;color:#18181b">`+
		`<div style="max-width:520px;margin:0 auto;background:#ffffff;border-radius:8px;padding:32px"><p style="margin:0 0 16px">%s</p>`, l.locale.Tag(), mail.Escape(greeting))
	for _, line := range lines {
		body.WriteString(`<p style="margin:0 0 12px">` + mail.Escape(line) + `</p>`)
	}
	if label, link := l.action(); link != "" {
		fmt.Fprintf(&body, `<p style="margin:24px 0"><a href="%s" style="background:#4f46e5;color:#ffffff;padding:12px 20px;border-radius:6px;text-decoration:none;display:inline-block">%s</a></p>`,
			mail.Escape(link), mail.Escape(label))
	}
	body.WriteString(`<p style="margin:16px 0 0;font-size:13px;color:#52525b">` + mail.Escape(l.organization) + `</p></div></body></html>`)
	return body.String()
}

func (l *letter) message() mail.Message {
	to, name, with := l.GuestEmail, l.GuestName, l.hostedBy.name
	if l.toHost {
		to, name, with = l.hostedBy.email, l.hostedBy.name, l.GuestName
	}
	lines, greeting := l.lines(), l.locale.Greeting(name)
	text := greeting + "\n\n" + strings.Join(lines, "\n") + "\n"
	if label, link := l.action(); link != "" {
		text += "\n" + label + ": " + link + "\n"
	}
	texts := headlines[l.happened]
	return mail.Message{
		To: to, Subject: l.locale.Pick(texts[0], texts[1]) + ": " + l.meeting.Name, Text: text + "\n" + l.organization + "\n", HTML: l.html(greeting, lines),
		Invite: l.invite(l.meeting.Name+" — "+with, strings.Join(lines, "\n")),
	}
}
