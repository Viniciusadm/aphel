package sharing

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/fault"
	"aphel/field"
	"aphel/migrate"
	"aphel/module"
	"aphel/record"
	"aphel/tenant"
)

const (
	ana, bia, leo, gone = "00000000-0000-4000-8000-00000000000a", "00000000-0000-4000-8000-00000000000b", "00000000-0000-4000-8000-00000000000c", "00000000-0000-4000-8000-00000000000d"
	sales               = "00000000-0000-4000-8000-0000000000aa"
	setup               = "CREATE TABLE books (id CHAR(36) PRIMARY KEY, title VARCHAR(50) NOT NULL, owner_id CHAR(36) NULL, deleted_at DATETIME(6) NULL);" +
		"INSERT INTO roles (id, `key`, name) VALUES ('role', 'reader', 'Reader');" +
		"INSERT INTO users (id, email, display_name, status, role_id) VALUES ('" + ana + "', 'ana@x', 'Ana', 'active', 'role'), ('" + bia + "', 'bia@x', 'Bia', 'active', 'role'), " +
		"('" + leo + "', 'leo@x', 'Leo', 'active', 'role'), ('" + gone + "', 'gone@x', 'Gone', 'deactivated', 'role');" +
		"INSERT INTO teams (id, name) VALUES ('" + sales + "', 'Sales');"
)

type library struct {
	*testing.T
	db   *database.DB
	base context.Context
}

func open(t *testing.T) *library {
	t.Helper()
	db := databasetest.Open(t)
	app, err := module.NewApp(module.Module{Key: "books", Required: true, Entities: []*record.Entity{{
		Type: "book", Table: "books", OwnerColumn: "owner_id", DeletedColumn: "deleted_at", Read: "book.read", Update: "book.update",
		Fields: []record.Field{{Key: "title", Type: field.Text}, {Key: "owner_id", Type: field.User}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate.Apply(t.Context(), db, migrate.Kernel); err != nil {
		t.Fatal(err)
	}
	if err := db.Session(t.Context(), func(session *database.Session) error { return session.Script(t.Context(), setup) }); err != nil {
		t.Fatal(err)
	}
	return &library{t, db, module.With(tenant.With(t.Context(), tenant.New("t", db)), app)}
}

func (l *library) as(user string, more ...access.Permission) context.Context {
	grants := []access.Grant{{Permission: "book.read", Reach: access.Own}, {Permission: "book.update", Reach: access.Own}}
	for _, permission := range more {
		grants = append(grants, access.Grant{Permission: permission, Reach: access.Organization})
	}
	return access.With(l.base, access.NewScope(user, access.MemberRole, grants))
}

func (l *library) inTeam(user string) context.Context {
	ctx := l.as(user)
	scope, _ := access.From(ctx)
	scope.TeamIDs = []string{sales}
	return ctx
}

func (l *library) book() string {
	l.Helper()
	id := clock.NewID()
	if _, err := database.Exec(l.base, l.db, "INSERT INTO books (id, title, owner_id) VALUES (?, 'A book', ?)", id, ana); err != nil {
		l.Fatal(err)
	}
	return id
}

func (l *library) share(book, kind, grantee, access string) *Share {
	l.Helper()
	added, err := create(l.as(ana), "book", book, CreateRequest{kind, grantee, access}, nil)
	if err != nil {
		l.Fatal(err)
	}
	return added
}

func (l *library) reaches(ctx context.Context, permission access.Permission, book string) bool {
	l.Helper()
	registry, err := module.Registry(ctx)
	if err != nil {
		l.Fatal(err)
	}
	scope, _ := access.From(ctx)
	visible, err := scope.Visible(permission)
	if err != nil {
		l.Fatal(err)
	}
	statement := database.NewStatement("SELECT 1 FROM books r WHERE r.id = ? AND ", book)
	registry.Find("book").Live(statement, scope, visible, "r")
	found, err := database.SelectFirst(ctx, l.db, database.Value[int], statement)
	if err != nil {
		l.Fatal(err)
	}
	return found != nil
}

func (l *library) events(book string) []string {
	l.Helper()
	found, err := database.All(l.base, l.db, database.Value[string], "SELECT event_type FROM domain_events WHERE record_id = ? ORDER BY occurred_at", book)
	if err != nil {
		l.Fatal(err)
	}
	return found
}

func refused(t *testing.T, situation string, err error, code string) {
	t.Helper()
	if !fault.Is(err, code) {
		t.Errorf("%s: got %v, expected %s", situation, err, code)
	}
}

func TestShares(t *testing.T) {
	l := open(t)
	for name, check := range map[string]func(*library){
		"open the record to the grantee only":           sharesOpenTheRecord,
		"belong to the owner":                           sharesBelongToTheOwner,
		"refuse unknown grantees":                       sharesRefuseUnknownGrantees,
		"are unique and limited":                        sharesAreLimited,
		"are added once by simultaneous requests":       sharesAreAddedOnce,
		"check the version they were read with":         sharesCheckTheVersion,
		"leave an event for what changed and no others": sharesLeaveEvents,
	} {
		t.Run(name, func(t *testing.T) { check(&library{t, l.db, l.base}) })
	}
}

func sharesOpenTheRecord(l *library) {
	book := l.book()
	if l.reaches(l.as(bia), "book.read", book) {
		l.Error("Bia reads a record nobody shared")
	}
	granted := l.share(book, onUser, bia, "read")
	if granted.Grantee.Name == nil || *granted.Grantee.Name != "Bia" || granted.SharedBy == nil || granted.SharedBy.Name != "Ana" {
		l.Errorf("answered %+v", granted)
	}
	l.share(book, onTeam, sales, "edit")
	for name, one := range map[string]struct {
		ctx         context.Context
		read, write bool
	}{
		"the owner":               {l.as(ana), true, true},
		"who can read":            {l.as(bia), true, false},
		"who is in the team":      {l.inTeam(leo), true, true},
		"who is out of the team":  {l.as(leo), false, false},
		"who is in both of these": {l.inTeam(bia), true, true},
	} {
		if read, write := l.reaches(one.ctx, "book.read", book), l.reaches(one.ctx, "book.update", book); read != one.read || write != one.write {
			l.Errorf("%s: reads %t, writes %t", name, read, write)
		}
	}
	if l.reaches(l.as(bia), "book.read", l.book()) {
		l.Error("sharing a record opened another")
	}
	if err := remove(l.as(ana), "book", book, granted.ID, nil); err != nil {
		l.Fatal(err)
	}
	if l.reaches(l.as(bia), "book.read", book) {
		l.Error("Bia still reads the record")
	}
}

func sharesBelongToTheOwner(l *library) {
	book := l.book()
	known := l.share(book, onUser, bia, "edit")
	seen, err := list(l.as(bia), "book", book)
	if err != nil || seen.CanManage || len(seen.Shares) != 1 || seen.OwnerID == nil || *seen.OwnerID != ana {
		l.Errorf("Bia sees %+v, %v", seen, err)
	}
	_, err = create(l.as(bia), "book", book, CreateRequest{onUser, leo, "read"}, nil)
	refused(l.T, "sharing what was shared", err, CodeNotAllowed)
	refused(l.T, "removing a share of others", remove(l.as(bia), "book", book, known.ID, nil), CodeNotAllowed)
	_, err = list(l.as(leo), "book", book)
	refused(l.T, "a record out of reach", err, "record_not_found")
	_, err = list(l.as(ana), "book", "nothing")
	refused(l.T, "a written id", err, "record_not_found")
	refused(l.T, "a share of another record", remove(l.as(ana), "book", l.book(), known.ID, nil), CodeNotFound)
	if err := remove(l.as(bia, access.RecordsShare), "book", book, known.ID, nil); err != nil {
		l.Errorf("who may share every record: %v", err)
	}
}

func sharesRefuseUnknownGrantees(l *library) {
	book := l.book()
	for name, one := range map[string]struct {
		request CreateRequest
		fields  []string
	}{
		"nothing filled":         {CreateRequest{}, []string{"grantee_type", "access", "grantee_id"}},
		"an unknown access":      {CreateRequest{onUser, bia, "own"}, []string{"access"}},
		"a deactivated member":   {CreateRequest{onUser, gone, "read"}, []string{"grantee_id"}},
		"a team as a member":     {CreateRequest{onUser, sales, "read"}, []string{"grantee_id"}},
		"a team that is unknown": {CreateRequest{onTeam, clock.NewID(), "read"}, []string{"grantee_id"}},
		"the owner":              {CreateRequest{onUser, strings.ToUpper(ana), "read"}, []string{"grantee_id"}},
	} {
		_, err := create(l.as(ana), "book", book, one.request, nil)
		var fields []string
		for _, problem := range fault.From(err).Fields {
			fields = append(fields, problem.Field)
		}
		if !slices.Equal(fields, one.fields) {
			l.Errorf("%s: problems on %v", name, fields)
		}
	}
	if left := l.events(book); len(left) != 0 {
		l.Errorf("refused shares left %v", left)
	}
}

func sharesAreLimited(l *library) {
	book := l.book()
	l.share(book, onUser, bia, "read")
	_, err := create(l.as(ana), "book", book, CreateRequest{onUser, bia, "edit"}, nil)
	refused(l.T, "sharing twice", err, CodeExists)
	values := make([]string, mostShares-1)
	for index := range values {
		values[index] = fmt.Sprintf("('%s', 'book', '%s', 'user', '%s', 'read')", clock.NewID(), book, clock.NewID())
	}
	if _, err := database.Exec(l.base, l.db, "INSERT INTO record_shares (id, record_type, record_id, grantee_type, grantee_id, access) VALUES "+strings.Join(values, ", ")); err != nil {
		l.Fatal(err)
	}
	_, err = create(l.as(ana), "book", book, CreateRequest{onUser, leo, "read"}, nil)
	refused(l.T, "one share too many", err, CodeLimitReached)
}

func sharesAreAddedOnce(l *library) {
	book := l.book()
	answers := make(chan error, 6)
	for range cap(answers) {
		go func() {
			_, err := create(l.as(ana), "book", book, CreateRequest{onUser, bia, "read"}, nil)
			answers <- err
		}()
	}
	added := 0
	for range cap(answers) {
		if err := <-answers; err == nil {
			added++
		} else if !fault.Is(err, CodeExists) && !fault.Is(err, fault.CodeConcurrent) {
			l.Errorf("a simultaneous share: got %v", err)
		}
	}
	if added != 1 || len(l.events(book)) != 1 {
		l.Errorf("%d requests added the share, with %d events", added, len(l.events(book)))
	}
}

func sharesCheckTheVersion(l *library) {
	book := l.book()
	first := l.share(book, onUser, bia, "read")
	changed, err := update(l.as(ana), "book", book, first.ID, &first.UpdatedAt.Time, UpdateRequest{"edit"}, nil)
	if err != nil || changed.Access != "edit" || !changed.UpdatedAt.After(first.UpdatedAt.Time) {
		l.Fatalf("%+v, %v", changed, err)
	}
	_, err = update(l.as(ana), "book", book, first.ID, new(first.UpdatedAt.Add(-time.Hour)), UpdateRequest{"read"}, nil)
	refused(l.T, "an old version", err, "version_conflict")
	same, err := update(l.as(ana), "book", book, first.ID, nil, UpdateRequest{" edit "}, nil)
	if err != nil || !same.UpdatedAt.Equal(changed.UpdatedAt.Time) {
		l.Errorf("an update without changes wrote %+v, %v", same, err)
	}
}

func sharesLeaveEvents(l *library) {
	book := l.book()
	known := l.share(book, onTeam, sales, "read")
	for _, access := range []string{"read", "edit"} {
		if _, err := update(l.as(ana), "book", book, known.ID, nil, UpdateRequest{access}, nil); err != nil {
			l.Fatal(err)
		}
	}
	if err := remove(l.as(ana), "book", book, known.ID, nil); err != nil {
		l.Fatal(err)
	}
	if found := l.events(book); !slices.Equal(found, []string{"record.shared", "record.share_updated", "record.unshared"}) {
		l.Errorf("the events are %v", found)
	}
	audited, err := database.All(l.base, l.db, database.Value[int], "SELECT JSON_LENGTH(changes) FROM audit_logs WHERE record_id = ? ORDER BY occurred_at", book)
	if err != nil || !slices.Equal(audited, []int{2, 1, 2}) {
		l.Errorf("audited %v, %v", audited, err)
	}
	noticed, err := database.All(l.base, l.db, database.Value[string], "SELECT user_id FROM security_events WHERE subject = ?", "book:"+book)
	if err != nil || !slices.Equal(noticed, []string{ana, ana, ana}) {
		l.Errorf("security events of %v, %v", noticed, err)
	}
}
