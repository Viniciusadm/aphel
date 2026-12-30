package entities

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/httpapi"
	"aphel/migrate"
	"aphel/module"
	"aphel/record"
	"aphel/tenant"
)

const (
	ana, bia   = "00000000-0000-4000-8000-00000000000a", "00000000-0000-4000-8000-00000000000b"
	assis, eca = "00000000-0000-4000-8000-0000000000c1", "00000000-0000-4000-8000-0000000000c2"
	hers       = "00000000-0000-4000-8000-0000000000d1"
	another    = "00000000-0000-4000-8000-0000000000d2"
	setup      = "CREATE TABLE authors (id CHAR(36) PRIMARY KEY, name VARCHAR(50) NOT NULL, updated_at DATETIME(6) NOT NULL DEFAULT '2020-01-01');" +
		"CREATE TABLE books (id CHAR(36) PRIMARY KEY, title VARCHAR(50) NOT NULL, author_id CHAR(36), owner_id CHAR(36), updated_at DATETIME(6) NOT NULL DEFAULT '2020-01-01');" +
		"INSERT INTO authors (id, name) VALUES ('" + assis + "', 'Assis'), ('" + eca + "', 'Eca');" +
		"INSERT INTO books (id, title, author_id, owner_id) VALUES ('" + hers + "', 'Hers', '" + assis + "', '" + ana + "'), ('" + another + "', 'Another', NULL, '" + bia + "');" +
		"INSERT INTO roles (id, `key`, name) VALUES ('role', 'member', 'Member');"
)

type library struct {
	*testing.T
	db   *database.DB
	base context.Context
}

func open(t *testing.T) *library {
	t.Helper()
	db := databasetest.Open(t)
	author := &record.Entity{Type: "author", Table: "authors", Read: "author.read", Title: "name", Fields: []record.Field{{Key: "name", Type: field.Text, Searchable: true}}}
	book := &record.Entity{
		Type: "book", Table: "books", OwnerColumn: "owner_id", Read: "book.read", Create: "book.create", Update: "book.update", Delete: "book.delete", Title: "title", Generic: true,
		Fields: []record.Field{{Key: "title", Type: field.Text}, {Key: "author_id", Type: field.Record, Config: field.Config{Target: "author"}}, {Key: "updated_at", Type: field.DateTime}},
	}
	letter := &record.Entity{Type: "letter", Table: "letters", Read: "letter.read", Fields: []record.Field{{Key: "text", Type: field.Text}}}
	app, err := module.NewApp(
		module.Module{Key: "books", Required: true, Entities: []*record.Entity{author, book}, Permissions: []access.Definition{
			{Permission: "author.read"}, {Permission: "book.read"}, {Permission: "book.create"}, {Permission: "book.update"},
		}},
		module.Module{Key: "letters", Entities: []*record.Entity{letter}, Permissions: []access.Definition{{Permission: "letter.read"}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	ctx := module.With(tenant.With(t.Context(), tenant.New("t", db)), app)
	if err := migrate.Apply(ctx, db, migrate.Kernel); err != nil {
		t.Fatal(err)
	}
	l := &library{t, db, ctx}
	l.run(setup)
	if err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return fields.Seed(ctx, tx, app.Records().All(), []string{"books"})
	}); err != nil {
		t.Fatal(err)
	}
	return l
}

func (l *library) run(statements string) {
	l.Helper()
	if err := l.db.Session(l.base, func(session *database.Session) error { return session.Script(l.base, statements) }); err != nil {
		l.Fatal(err)
	}
}

func (l *library) as(reach access.Reach, permissions ...access.Permission) context.Context {
	var grants []access.Grant
	for _, permission := range permissions {
		grants = append(grants, access.Grant{Permission: permission, Reach: reach})
	}
	return access.With(l.base, access.NewScope(ana, access.MemberRole, grants))
}

func (l *library) call(ctx context.Context, method, path, body string) (int, map[string]any) {
	l.Helper()
	router := httpapi.NewRouter(http.NotFoundHandler())
	Mount(httpapi.NewGroup(router, func(next httpapi.Handler) httpapi.Handler { return next }))
	request := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	answer := httptest.NewRecorder()
	router.ServeHTTP(answer, request)
	var written struct{ Data map[string]any }
	if answer.Body.Len() > 0 {
		if err := json.Unmarshal(answer.Body.Bytes(), &written); err != nil {
			l.Fatalf("%s %s answered %s", method, path, answer.Body)
		}
	}
	return answer.Code, written.Data
}

func TestIdentitiesOfOptionsAreChecked(t *testing.T) {
	for written, count := range map[string]int{"": 0, " , ": 0, ana + ", " + bia: 2, strings.Repeat(ana+",", mostRequested): mostRequested} {
		if ids, err := (optionsQuery{IDs: &written}).identities(); err != nil || len(ids) != count {
			t.Errorf("%q: %d identities, %v", written, len(ids), err)
		}
	}
	for _, written := range []string{"x", ana + ",x", strings.Repeat(ana+",", mostRequested+1)} {
		if _, err := (optionsQuery{IDs: &written}).identities(); !fault.Is(err, codeOptionsInvalid) {
			t.Errorf("%.40q: got %v", written, err)
		}
	}
}

func TestEntities(t *testing.T) {
	l := open(t)
	for _, one := range []struct {
		name  string
		check func(*library)
	}{
		{"are listed for who may use them", entitiesFollowTheReader},
		{"options are chosen by who changes the record", optionsAreForWhoChanges},
		{"options are named for who reads the record", namesAreForWhoReads},
		{"the access tells what exists from what is readable", accessTellsWhatExists},
		{"records change only over the expected version", changesNeedTheVersion},
	} {
		t.Run(one.name, func(t *testing.T) { one.check(&library{t, l.db, l.base}) })
	}
}

func entitiesFollowTheReader(l *library) {
	for name, one := range map[string]struct {
		ctx  context.Context
		seen []string
	}{
		"who reads books":                {l.as(access.Own, "book.read"), []string{"book"}},
		"who only creates books":         {l.as(access.Own, "book.create"), []string{"book"}},
		"who only updates books":         {l.as(access.Own, "book.update"), nil},
		"who manages settings":           {l.as(access.Organization, access.SettingsManage), []string{"author", "book"}},
		"who reads of a disabled module": {l.as(access.Organization, "letter.read"), nil},
	} {
		views, err := list(one.ctx)
		var seen []string
		for index := range views {
			seen = append(seen, views[index].Type)
		}
		slices.Sort(seen)
		if err != nil || !slices.Equal(seen, one.seen) {
			l.Errorf("%s sees %v, %v", name, seen, err)
		}
	}
	views, err := list(l.as(access.Own, "book.read", "book.update"))
	if err != nil {
		l.Fatal(err)
	}
	if view := views[0]; view.Access != (Reach{Read: true, Update: true}) || view.Permissions.Create == nil || view.Permissions.Delete != nil {
		l.Errorf("the book is %+v with %+v", view.Access, view.Permissions)
	}
}

func optionsAreForWhoChanges(l *library) {
	choose := func(ctx context.Context, wanted optionsQuery) ([]Option, error) {
		return optionsOf(ctx, "book", "author_id", wanted, nil)
	}
	for _, permission := range []access.Permission{"book.create", "book.update"} {
		if options, err := choose(l.as(access.Own, permission), optionsQuery{}); err != nil || len(options) != 2 {
			l.Errorf("with %s: %+v, %v", permission, options, err)
		}
	}
	options, err := choose(l.as(access.Own, "book.update"), optionsQuery{Search: new(" Ass ")})
	if err != nil || len(options) != 1 || options[0].ID != assis || *options[0].Title != "Assis" {
		l.Errorf("searching: %+v, %v", options, err)
	}
	if options, err := choose(l.as(access.Own, "book.update"), optionsQuery{Limit: new(uint64(0))}); err != nil || len(options) != 1 {
		l.Errorf("the smallest limit: %+v, %v", options, err)
	}
	if _, err := choose(l.as(access.Own, "book.read"), optionsQuery{}); !fault.Is(err, access.CodePermissionDenied) {
		l.Errorf("who only reads: %v", err)
	}
	for _, key := range []string{"title", "nothing"} {
		if _, err := optionsOf(l.as(access.Own, "book.update"), "book", key, optionsQuery{}, nil); !fault.Is(err, codeFieldNotFound) {
			l.Errorf("the field %s: %v", key, err)
		}
	}
}

func namesAreForWhoReads(l *library) {
	ids := []string{eca, clock.NewID(), assis, eca}
	options, err := optionsOf(l.as(access.Own, "book.read"), "book", "author_id", optionsQuery{}, ids)
	if err != nil || len(options) != 2 || options[0].ID != eca || options[1].ID != assis {
		l.Errorf("named %+v, %v", options, err)
	}
	if _, err := optionsOf(l.as(access.Own, "book.update"), "book", "author_id", optionsQuery{}, ids); !fault.Is(err, access.CodePermissionDenied) {
		l.Errorf("who does not read books: %v", err)
	}
	restrict := func(level string) {
		l.run("DELETE FROM field_permissions; INSERT INTO field_permissions (role_id, field_id, record_type, access) SELECT 'role', id, record_type, '" + level + "' FROM field_definitions WHERE `key` = 'author_id'")
		fields.Changed(l.base)
	}
	defer func() {
		l.run("DELETE FROM field_permissions")
		fields.Changed(l.base)
	}()
	ctx := l.as(access.Own, "book.read", "book.update")
	restrict("read_only")
	if _, err := optionsOf(ctx, "book", "author_id", optionsQuery{}, nil); !fault.Is(err, access.CodePermissionDenied) {
		l.Errorf("choosing in a read-only field: %v", err)
	}
	if options, err := optionsOf(ctx, "book", "author_id", optionsQuery{}, ids); err != nil || len(options) != 2 {
		l.Errorf("naming in a read-only field: %+v, %v", options, err)
	}
	restrict("hidden")
	if options, err := optionsOf(ctx, "book", "author_id", optionsQuery{}, ids); err == nil {
		l.Errorf("naming in a hidden field: %+v", options)
	}
}

func accessTellsWhatExists(l *library) {
	for id, wanted := range map[string]Accessible{hers: {true, true}, another: {true, false}, clock.NewID(): {}} {
		status, known := l.call(l.as(access.Own, "book.read"), http.MethodGet, "/entities/book/records/"+id+"/access", "")
		if status != http.StatusOK || known["exists"] != wanted.Exists || known["readable"] != wanted.Readable {
			l.Errorf("%s: %d %v", id, status, known)
		}
	}
	if status, _ := l.call(l.as(access.Own), http.MethodGet, "/entities/book/records/"+hers+"/access", ""); status != http.StatusForbidden {
		l.Errorf("without permission: %d", status)
	}
	for id, wanted := range map[string]int{hers: http.StatusOK, another: http.StatusNotFound} {
		if status, _ := l.call(l.as(access.Own, "book.read"), http.MethodGet, "/entities/book/records/"+id, ""); status != wanted {
			l.Errorf("reading %s: %d", id, status)
		}
	}
	if status, _ := l.call(l.as(access.Own, "book.read"), http.MethodGet, "/entities/unknown/records/"+hers, ""); status != http.StatusNotFound {
		l.Errorf("an unknown entity: %d", status)
	}
}

func changesNeedTheVersion(l *library) {
	ctx := l.as(access.Own, "book.read", "book.update")
	path := "/entities/book/records/"
	status, changed := l.call(ctx, http.MethodPatch, path+hers, `{"title": "New", "_expected_updated_at": "2020-01-01T00:00:00Z"}`)
	if status != http.StatusOK || changed["title"] != "New" {
		l.Errorf("over the current version: %d %v", status, changed)
	}
	if status, _ := l.call(ctx, http.MethodPatch, path+hers, `{"title": "Late", "_expected_updated_at": "2020-01-01T00:00:00Z"}`); status != http.StatusConflict {
		l.Errorf("over an old version: %d", status)
	}
	if status, _ := l.call(ctx, http.MethodPatch, path+another, `{"title": "Stolen"}`); status != http.StatusNotFound {
		l.Errorf("a record she does not see: %d", status)
	}
	titles, err := database.All(l.base, l.db, database.Value[string], "SELECT title FROM books ORDER BY title")
	if err != nil || !slices.Equal(titles, []string{"Another", "New"}) {
		l.Errorf("the titles are %v, %v", titles, err)
	}
}
