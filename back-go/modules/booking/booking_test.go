package booking

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"aphel/clock"
	"aphel/fault"
	"aphel/mail"
	"aphel/payload"
	"aphel/worktime"
)

func at(t *testing.T, written string) time.Time {
	t.Helper()
	moment, valid := parseInstant(written)
	if !valid {
		t.Fatalf("%q is not a moment", written)
	}
	return moment
}

func saoPaulo(t *testing.T) *time.Location {
	t.Helper()
	zone, valid := clock.Zone("America/Sao_Paulo")
	if !valid {
		t.Fatal("no zone")
	}
	return zone
}

func fieldsOf(problems fault.Problems) (names []string) {
	for _, problem := range problems {
		names = append(names, problem.Field)
	}
	return names
}

func starts(free []slot) (shown []string) {
	for _, one := range free {
		shown = append(shown, clock.Text(one.StartsAt.Time))
	}
	return shown
}

func morning(t *testing.T) *opening {
	return &opening{
		agenda: &agenda{zone: saoPaulo(t), weekly: []worktime.Interval{{Weekday: 1, Start: 540, End: 660}}, horizon: 60},
		length: 30 * time.Minute, step: 30 * time.Minute,
	}
}

func TestFreeSlots(t *testing.T) {
	monday, next, now := at(t, "2026-11-02T00:00:00-03:00"), at(t, "2026-11-03T00:00:00-03:00"), at(t, "2026-11-01T12:00:00Z")
	all := []string{"2026-11-02T12:00:00Z", "2026-11-02T12:30:00Z", "2026-11-02T13:00:00Z", "2026-11-02T13:30:00Z"}
	meeting := []worktime.Span{{From: at(t, "2026-11-02T12:30:00Z"), To: at(t, "2026-11-02T13:00:00Z")}}
	for name, known := range map[string]struct {
		change func(*opening)
		wanted []string
	}{
		"every slot":             {func(*opening) {}, all},
		"busy time is skipped":   {func(o *opening) { o.busy = meeting }, []string{all[0], all[2], all[3]}},
		"buffers guard meetings": {func(o *opening) { o.booked, o.before = meeting, 15 }, []string{all[0], all[3]}},
		"a full day is closed":   {func(o *opening) { o.booked, o.perDay = meeting, new(uint32(1)) }, nil},
		"notice":                 {func(o *opening) { o.notice = 24*60 + 45 }, all[2:]},
		"horizon":                {func(o *opening) { o.horizon = 0 }, nil},
		"longer than the hours":  {func(o *opening) { o.length = 3 * time.Hour }, nil},
		"no step":                {func(o *opening) { o.step = 0 }, nil},
	} {
		open := morning(t)
		known.change(open)
		if got := starts(open.slots(monday, next, now)); !reflect.DeepEqual(got, known.wanted) {
			t.Errorf("%s: %v", name, got)
		}
	}
	if got := starts(merged(append(morning(t).slots(monday, next, now), morning(t).slots(monday, next, now)...))); !reflect.DeepEqual(got, all) {
		t.Errorf("merged: %v", got)
	}
}

func TestTokens(t *testing.T) {
	signs, id := signer(make([]byte, keySize)), "0190a1b2-0000-7000-8000-000000000001"
	content, signature := splitToken(" " + signs.token(id) + " ")
	if !signs.verified(content, signature) || signer("other").verified(content, signature) || signer(nil).verified(content, signature) {
		t.Error("the signature does not tell who signed")
	}
	for _, refused := range []string{"", "x", strings.Repeat("a", 97), signs.token(id)[1:]} {
		if content, _ := splitToken(refused); content != nil {
			t.Errorf("%q was read", refused)
		}
	}
}

func TestSlugs(t *testing.T) {
	for written, wanted := range map[string]string{" Reunião de Início! ": "reuniao-de-inicio", "--": "", "日本": "", strings.Repeat("ab ", 40): strings.TrimSuffix(strings.Repeat("ab-", 24), "-")} {
		if got := slugify(written); !strings.HasPrefix(got, wanted) || len(got) > longestSlug-7 {
			t.Errorf("%q: %q", written, got)
		}
	}
	for slug, valid := range map[string]bool{"abc": true, "a-1": true, "ab": false, "-ab": false, "a--b": false, "manage": false, "Abc": false} {
		if validSlug(slug) != valid {
			t.Errorf("%q: expected %v", slug, valid)
		}
	}
}

func TestQuestionRules(t *testing.T) {
	var c checking
	options := []contactField{{Key: "phone"}}
	accepted := c.questions([]questionRequest{
		{Label: " Seu Celular ", ContactField: new("phone")}, {Label: " "}, {Label: "x", Key: new("email")}, {Label: "Seu celular"},
		{Label: "y", ContactField: new("nope")}, {Label: "z", ContactField: new("phone")}, {Label: "??"},
	}, options)
	if len(accepted) != 2 || accepted[0].Key != "seu_celular" || accepted[1].Key != "question_7" {
		t.Errorf("got %+v", accepted)
	}
	wanted := []string{"questions.1.label", "questions.2.key", "questions.3.key", "questions.4.contact_field", "questions.5.contact_field"}
	if got := fieldsOf(c.Problems); !reflect.DeepEqual(got, wanted) {
		t.Errorf("got %v", got)
	}
}

func TestAvailabilityRules(t *testing.T) {
	var request availabilityRequest
	if err := payload.Decode([]byte(`{"timezone":"Mars","min_notice_minutes":43201,"max_per_day":0,"horizon_days":0}`), &request); err != nil {
		t.Fatal(err)
	}
	refused := fault.From(request.apply(&agenda{zone: saoPaulo(t)}))
	if got := fieldsOf(refused.Fields); !reflect.DeepEqual(got, []string{"timezone", "min_notice_minutes", "max_per_day", "horizon_days"}) {
		t.Errorf("got %v", got)
	}
	known := &agenda{zone: saoPaulo(t), perDay: new(uint32(3))}
	if err := (&availabilityRequest{PerDay: payload.Optional[uint32]{Set: true}}).apply(known); err != nil || known.perDay != nil {
		t.Errorf("%v, %v", err, known.perDay)
	}
}

func asking() *meetingType {
	return &meetingType{Name: "Conversa", Duration: 30, Protected: true, Place: new("Sala 1"), Location: address, Questions: []question{
		{Key: "fone", Label: "Fone", Required: true, ContactField: new("phone")}, {Key: "tema", Label: "Tema", ContactField: new("interest")},
	}}
}

func TestGuests(t *testing.T) {
	request := &bookRequest{StartsAt: "2026-11-02T09:00:00-03:00", Name: " Ana ", Email: "<ANA@x.com>", Timezone: new("Nowhere"), Locale: new("pt-BR"), Answers: map[string]any{"fone": 12, "tema": " "}}
	accepted, err := asking().wanted(request)
	if err != nil || accepted.GuestEmail != "ana@x.com" || accepted.GuestName != "Ana" || accepted.GuestZone != nil || !reflect.DeepEqual(accepted.Answers, map[string]any{"fone": "12"}) {
		t.Errorf("%+v, %v", accepted, err)
	}
	if ends := clock.Text(accepted.EndsAt.Time); ends != "2026-11-02T12:30:00Z" {
		t.Errorf("ends at %s", ends)
	}
	request.Trap = new("x")
	if _, err := asking().wanted(request); !fault.Is(err, codeRejected) {
		t.Errorf("the trap was ignored: %v", err)
	}
	_, err = asking().wanted(&bookRequest{})
	if got := fieldsOf(fault.From(err).Fields); !reflect.DeepEqual(got, []string{"starts_at", "name", "email", "answers.fone"}) {
		t.Errorf("got %v", got)
	}
}

func TestAnswersFillThePerson(t *testing.T) {
	values := asking().mapped(map[string]any{"fone": "12", "tema": "x"}, map[string]any{"email": "a@b.c"})
	custom := values["custom_fields"]
	if values["phone"] != "12" || !reflect.DeepEqual(custom, map[string]any{"interest": "x"}) {
		t.Errorf("got %v", values)
	}
}

func TestLetters(t *testing.T) {
	written := &letter{
		booking: &booking{ID: "one", GuestName: "Ana; B", GuestEmail: "ana@x.com", Revision: 1, StartsAt: clock.Moment{Time: at(t, "2026-11-02T12:00:00Z")}, EndsAt: clock.Moment{Time: at(t, "2026-11-02T12:30:00Z")}, Answers: map[string]any{"fone": "12"}},
		meeting: asking(), hostedBy: &host{name: "Beto", email: "beto@x.com"}, happened: wasBooked, organization: "Casa & Cia", manageURL: "https://x/m", bookURL: "https://x/b",
		zone: saoPaulo(t), locale: mail.Portuguese,
	}
	guest := written.message()
	for _, wanted := range []string{"02/11/2026, 09:00–09:30 (America/Sao_Paulo)", "Endereço: Sala 1", "Remarcar ou cancelar: https://x/m", "Com: Beto"} {
		if !strings.Contains(guest.Text, wanted) {
			t.Errorf("the guest does not read %q in %s", wanted, guest.Text)
		}
	}
	if strings.Contains(guest.Text, "Fone") || !strings.Contains(guest.HTML, "Casa &amp; Cia") || !strings.Contains(guest.Invite.Content, "ATTENDEE;CN=Ana B;") {
		t.Errorf("got %+v", guest)
	}
	written.toHost, written.happened, written.locale = true, wasCanceled, mail.English
	host := written.message()
	if host.Subject != "Meeting canceled: Conversa" || host.To != "beto@x.com" || !strings.Contains(host.Text, "Fone: 12") || strings.Contains(host.Text, "https://") || host.Invite.Method != "CANCEL" {
		t.Errorf("got %+v", host)
	}
	for _, line := range strings.Split(guest.Invite.Content, "\r\n") {
		if len(line) > widestLine+1 {
			t.Errorf("%q is too wide", line)
		}
	}
}
