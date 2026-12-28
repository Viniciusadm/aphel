package booking

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"aphel/mail"
)

const widestLine = 73

var calendarEscapes = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\n", `\n`, "\r", "")

func without(text, unwanted string) string {
	return strings.Map(func(letter rune) rune {
		if strings.ContainsRune(unwanted, letter) {
			return -1
		}
		return letter
	}, text)
}

func mailbox(address string) string {
	return strings.Map(func(letter rune) rune {
		if unicode.IsSpace(letter) {
			return -1
		}
		return letter
	}, without(address, `";`))
}

func folded(line string) string {
	var written strings.Builder
	width := 0
	for _, letter := range line {
		size := utf8.RuneLen(letter)
		if width+size > widestLine {
			written.WriteString("\r\n ")
			width = 1
		}
		written.WriteRune(letter)
		width += size
	}
	return written.String()
}

func (l *letter) invite(summary, description string) *mail.Invite {
	method, state, taking := "REQUEST", "CONFIRMED", "ACCEPTED"
	if l.happened == wasCanceled {
		method, state, taking = "CANCEL", "CANCELLED", "DECLINED"
	}
	moment := func(at time.Time) string { return at.UTC().Format("20060102T150405Z") }
	lines := []string{
		"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//Aphel CRM//Booking//PT", "CALSCALE:GREGORIAN", "METHOD:" + method, "BEGIN:VEVENT",
		"UID:" + l.ID + "@aphel-booking", fmt.Sprintf("SEQUENCE:%d", l.Revision), "DTSTAMP:" + moment(l.now), "DTSTART:" + moment(l.StartsAt.Time), "DTEND:" + moment(l.EndsAt.Time),
		"SUMMARY:" + calendarEscapes.Replace(summary), "DESCRIPTION:" + calendarEscapes.Replace(description),
	}
	if place := trimmed(l.meeting.Place); place != nil {
		lines = append(lines, "LOCATION:"+calendarEscapes.Replace(*l.meeting.Place))
	}
	const unsafe = "\"\r\n;:,"
	lines = append(lines,
		"ORGANIZER;CN="+without(l.hostedBy.name, unsafe)+":mailto:"+mailbox(l.hostedBy.email),
		"ATTENDEE;CN="+without(l.GuestName, unsafe)+";ROLE=REQ-PARTICIPANT;PARTSTAT="+taking+";RSVP=FALSE:mailto:"+mailbox(l.GuestEmail),
		"STATUS:"+state, "TRANSP:OPAQUE", "END:VEVENT", "END:VCALENDAR",
	)
	for index, line := range lines {
		lines[index] = folded(line)
	}
	return &mail.Invite{Method: method, Content: strings.Join(lines, "\r\n") + "\r\n"}
}
