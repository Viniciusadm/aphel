package feed

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/fault"
	"aphel/field"
	"aphel/jobs"
	"aphel/migrate"
	"aphel/module"
	"aphel/record"
	"aphel/tenant"
)

const (
	ana, bia = "00000000-0000-4000-8000-00000000000a", "00000000-0000-4000-8000-00000000000b"
	setup    = "CREATE TABLE books (id CHAR(36) PRIMARY KEY, title VARCHAR(50) NOT NULL, owner_id CHAR(36) NULL);" +
		"INSERT INTO roles (id, `key`, name) VALUES ('role', 'reader', 'Reader');" +
		"INSERT INTO users (id, email, display_name, role_id) VALUES ('" + ana + "', 'ana@x', 'Ana', 'role'), ('" + bia + "', 'bia@x', 'Bia', 'role');"
)

type stage struct {
	*testing.T
	db   *database.DB
	base context.Context
}

func open(t *testing.T) *stage {
	t.Helper()
	db := databasetest.Open(t)
	book := &record.Entity{Type: "book", Table: "books", OwnerColumn: "owner_id", Read: "book.read", Fields: []record.Field{{Key: "title", Type: field.Text}}}
	letter := &record.Entity{Type: "letter", Table: "letters", Read: "letter.read", Fields: []record.Field{{Key: "title", Type: field.Text}}}
	app, err := module.NewApp(module.Module{Key: "books", Required: true, Entities: []*record.Entity{book}}, module.Module{Key: "letters", Entities: []*record.Entity{letter}})
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate.Apply(t.Context(), db, migrate.Kernel); err != nil {
		t.Fatal(err)
	}
	if err := db.Session(t.Context(), func(session *database.Session) error { return session.Script(t.Context(), setup) }); err != nil {
		t.Fatal(err)
	}
	return &stage{t, db, module.With(tenant.With(t.Context(), tenant.New("t", db)), app)}
}

func (s *stage) as(user string, reach access.Reach) context.Context {
	return access.With(s.base, access.NewScope(user, access.MemberRole, []access.Grant{{Permission: "book.read", Reach: reach}, {Permission: "letter.read", Reach: reach}}))
}

func (s *stage) clear() {
	s.Helper()
	if _, err := database.Exec(s.base, s.db, "TRUNCATE TABLE record_changes"); err != nil {
		s.Fatal(err)
	}
}

func (s *stage) deliver(event change.Event) {
	s.Helper()
	if err := keep(s.base, event); err != nil {
		s.Fatal(err)
	}
}

func (s *stage) happen(kind string, record *change.Ref, payload string) {
	s.Helper()
	s.deliver(change.Event{ID: clock.NewID(), Type: kind, Record: record, Payload: json.RawMessage(payload), OccurredAt: clock.Now()})
}

func (s *stage) book(owner string) *change.Ref {
	s.Helper()
	id := clock.NewID()
	if _, err := database.Exec(s.base, s.db, "INSERT INTO books (id, title, owner_id) VALUES (?, 'A', ?)", id, owner); err != nil {
		s.Fatal(err)
	}
	return &change.Ref{Type: "book", ID: id}
}

func (s *stage) page(ctx context.Context, wanted Filter, since uint64, limit int) *Changes {
	s.Helper()
	page, err := Page(ctx, wanted, since, limit)
	if err != nil {
		s.Fatal(err)
	}
	return page
}

func kinds(page *Changes) []string {
	found := []string{}
	for _, change := range page.Data {
		found = append(found, change.Type)
	}
	return found
}

func TestChanges(t *testing.T) {
	s := open(t)
	for name, check := range map[string]func(*stage){
		"are kept once with the names of their fields": changesAreKeptOnce,
		"are seen by who sees the record":              changesFollowTheRecord,
		"are filtered by type or by event":             changesAreFiltered,
		"advance past what is hidden and tell a loss":  changesAdvance,
		"are followed by a stream":                     changesAreStreamed,
		"are forgotten after a day":                    changesAreForgotten,
	} {
		t.Run(name, func(t *testing.T) {
			s := &stage{t, s.db, s.base}
			s.clear()
			check(s)
		})
	}
}

func changesAreKeptOnce(s *stage) {
	again := change.Event{ID: clock.NewID(), Type: "note.created", Payload: json.RawMessage(`[]`), OccurredAt: clock.Now()}
	s.deliver(again)
	s.deliver(again)
	s.happen("book.updated", s.book(ana), `{"changes": [{"field": "title", "new": "secret"}, {"field": 7}, {"field": "pages"}]}`)
	s.happen("book.read", nil, `{"changes": "nothing"}`)
	s.happen("book.many", nil, `{"changes": [`+strings.Repeat(`{"field": "x"}, `, mostFields)+`{"field": "y"}]}`)
	page := s.page(s.as(ana, access.Own), Filter{}, 0, 10)
	if !slices.Equal(kinds(page), []string{"note.created", "book.updated", "book.read", "book.many"}) {
		s.Fatalf("kept %v", kinds(page))
	}
	if !slices.Equal(page.Data[1].Fields, []string{"title", "pages"}) || len(page.Data[2].Fields) != 0 || len(page.Data[3].Fields) != mostFields {
		s.Errorf("kept %+v", page.Data)
	}
}

func changesFollowTheRecord(s *stage) {
	s.happen("book.of_ana", s.book(ana), `{}`)
	s.happen("book.of_bia", s.book(bia), `{}`)
	s.happen("letter.of_a_disabled_module", &change.Ref{Type: "letter", ID: clock.NewID()}, `{}`)
	s.happen("unknown.kind", &change.Ref{Type: "unknown", ID: clock.NewID()}, `{}`)
	s.happen("settings.changed", nil, `{}`)
	s.happen("notice.for_bia", nil, `{"audience_user_id": "`+bia+`"}`)
	s.happen("notice.for_nobody", nil, `{"audience_user_id": "everyone"}`)
	for name, one := range map[string]struct {
		ctx  context.Context
		seen []string
	}{
		"Ana with her own records": {s.as(ana, access.Own), []string{"book.of_ana", "settings.changed", "notice.for_nobody"}},
		"Bia with every record":    {s.as(bia, access.Organization), []string{"book.of_ana", "book.of_bia", "settings.changed", "notice.for_bia", "notice.for_nobody"}},
		"who reads no book":        {access.With(s.base, access.NewScope(ana, access.MemberRole, nil)), []string{"settings.changed", "notice.for_nobody"}},
	} {
		if page := s.page(one.ctx, Filter{}, 0, 100); !slices.Equal(kinds(page), one.seen) {
			s.Errorf("%s: sees %v", name, kinds(page))
		}
	}
}

func changesAreFiltered(s *stage) {
	s.happen("book.created", s.book(ana), `{}`)
	s.happen("book_shelf.created", nil, `{}`)
	s.happen("bookish.created", nil, `{}`)
	for name, one := range map[string]struct {
		wanted Filter
		seen   []string
	}{
		"a prefix with an underscore": {Filter{Events: []string{"book_"}}, []string{"book_shelf.created"}},
		"a record type":               {Filter{RecordTypes: []string{"book"}}, []string{"book.created"}},
		"any of both":                 {Filter{RecordTypes: []string{"book"}, Events: []string{"bookish."}}, []string{"book.created", "bookish.created"}},
	} {
		if page := s.page(s.as(ana, access.Own), one.wanted, 0, 100); !slices.Equal(kinds(page), one.seen) {
			s.Errorf("%s: sees %v", name, kinds(page))
		}
	}
}

func changesAdvance(s *stage) {
	s.happen("one.created", nil, `{}`)
	s.happen("book.created", s.book(bia), `{}`)
	s.happen("three.created", nil, `{}`)
	ctx := s.as(ana, access.Own)
	if page := s.page(ctx, Filter{}, 1, 1); len(page.Data) != 0 || page.Next != 2 || page.Reset {
		s.Errorf("a hidden change stopped the reading: %+v", page)
	}
	if page := s.page(ctx, Filter{}, 3, 10); len(page.Data) != 0 || page.Next != 3 {
		s.Errorf("the end moved: %+v", page)
	}
	if _, err := database.Exec(s.base, s.db, "DELETE FROM record_changes WHERE seq < 3"); err != nil {
		s.Fatal(err)
	}
	for since, reset := range map[uint64]bool{0: false, 1: true, 2: false} {
		if page := s.page(ctx, Filter{}, since, 10); page.Reset != reset || page.Next != 3 {
			s.Errorf("since %d: %+v", since, page)
		}
	}
	if seq, err := latest(ctx); err != nil || seq != 3 {
		s.Errorf("the latest is %d, %v", seq, err)
	}
}

func changesAreStreamed(s *stage) {
	s.happen("one.created", nil, `{}`)
	written := httptest.NewRecorder()
	if wrote, next := follow(s.as(ana, access.Own), written, Filter{}, 0); !wrote || next != 1 {
		s.Errorf("wrote %t up to %d", wrote, next)
	}
	if text := written.Body.String(); !strings.HasPrefix(text, "event: change\nid: 1\ndata: {\"seq\":1,\"event_type\":\"one.created\"") || !strings.HasSuffix(text, "\n\n") {
		s.Errorf("wrote %q", text)
	}
	quiet := httptest.NewRecorder()
	if wrote, next := follow(s.as(ana, access.Own), quiet, Filter{}, 1); wrote || next != 1 || quiet.Body.Len() != 0 {
		s.Errorf("without news it wrote %q", quiet.Body)
	}
	failing := httptest.NewRecorder()
	if wrote, next := follow(s.base, failing, Filter{}, 1); !wrote || next != 1 || !strings.HasPrefix(failing.Body.String(), "event: error\n") {
		s.Errorf("a failure wrote %q and moved to %d", failing.Body, next)
	}
}

func changesAreForgotten(s *stage) {
	s.happen("old.created", nil, `{}`)
	s.happen("new.created", nil, `{}`)
	if _, err := database.Exec(s.base, s.db, "UPDATE record_changes SET created_at = UTC_TIMESTAMP(6) - INTERVAL 25 HOUR WHERE event_type = 'old.created'"); err != nil {
		s.Fatal(err)
	}
	if err := Prune(s.base, jobs.Reserved{}); err != nil {
		s.Fatal(err)
	}
	if page := s.page(s.as(ana, access.Own), Filter{}, 0, 10); !slices.Equal(kinds(page), []string{"new.created"}) {
		s.Errorf("left %v", kinds(page))
	}
}

func TestFiltersAcceptAFewLowercasePrefixes(t *testing.T) {
	for written, wanted := range map[string][]string{
		"": nil, " , ": nil, "book., deal_x.won ,9": {"book.", "deal_x.won", "9"}, strings.Repeat("a,", mostPrefixes): slices.Repeat([]string{"a"}, mostPrefixes),
	} {
		if found, err := newFilter(nil, &written); err != nil || !slices.Equal(found.Events, wanted) {
			t.Errorf("%q: %v, %v", written, found.Events, err)
		}
	}
	for _, written := range []string{"Book.", "book%", "book.*", strings.Repeat("a", longestPrefix+1), strings.Repeat("a,", mostPrefixes+1)} {
		if _, err := newFilter(nil, &written); fault.From(err).Kind != fault.Validation {
			t.Errorf("%q: got %v", written, err)
		}
	}
}

func TestAStreamResumesFromTheLastEvent(t *testing.T) {
	for header, one := range map[string]struct {
		since   uint64
		resumed bool
	}{"": {0, false}, "42": {42, true}, "-1": {0, false}, "x": {0, false}} {
		request := httptest.NewRequest("GET", "/changes/stream", nil)
		request.Header.Set("Last-Event-ID", header)
		if since, resumed := Resumed(request); since != one.since || resumed != one.resumed {
			t.Errorf("%q: %d, %t", header, since, resumed)
		}
	}
}
