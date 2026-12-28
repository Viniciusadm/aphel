package objects

import (
	"context"
	"slices"
	"strings"
	"testing"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/migrate"
	"aphel/module"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

const (
	ana   = "00000000-0000-4000-8000-00000000000a"
	setup = "INSERT INTO organization_settings (id, name) VALUES (1, 'Library'); INSERT INTO roles (id, `key`, name) VALUES ('role', 'reader', 'Reader');" +
		"INSERT INTO users (id, email, display_name, role_id) VALUES ('" + ana + "', 'ana@x', 'Ana', 'role');" +
		"INSERT INTO custom_objects (id, `key`, label_singular, label_plural, is_active, position) VALUES ('shelf', 'shelf', 'Shelf', 'Shelves', TRUE, 2), " +
		"('book', 'book', 'Book', 'Books', TRUE, 1), ('cover', 'cover', 'Cover', 'Covers', TRUE, 3), ('gone', 'gone', 'Gone', 'Gone', FALSE, 0);" +
		"INSERT INTO field_definitions (id, record_type, `key`, label, field_type) SELECT CONCAT(id, '-name'), CONCAT('custom.', `key`), 'name', 'Name', 'text' FROM custom_objects;" +
		"INSERT INTO relationship_definitions (id, `key`, inverse_key, from_type, to_type, cardinality, from_label, to_label, is_required, on_delete) VALUES " +
		"('holds', 'books', 'shelf', 'custom.shelf', 'custom.book', 'one_to_many', 'Books', 'Shelf', TRUE, 'restrict'), " +
		"('wraps', 'cover', 'book', 'custom.book', 'custom.cover', 'one_to_one', 'Cover', 'Book', FALSE, 'unlink'), " +
		"('cites', 'cited', 'cited_by', 'custom.book', 'custom.book', 'many_to_many', 'Cited', 'Cited by', FALSE, 'unlink');"
)

type library struct {
	*testing.T
	db   *database.DB
	base context.Context
}

func open(t *testing.T) *library {
	t.Helper()
	db := databasetest.Open(t)
	app, err := module.NewApp(module.Module{Key: "kernel", Required: true, Extensions: []any{module.PermissionSource(Permissions), module.RecordSource(Register), Hooks}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := module.With(tenant.With(t.Context(), tenant.New("t", db)), app)
	if err := migrate.Apply(ctx, db, migrate.Kernel); err != nil {
		t.Fatal(err)
	}
	l := &library{t, db, ctx}
	l.run(setup)
	return l
}

func (l *library) run(statements string) {
	l.Helper()
	if err := l.db.Session(l.base, func(session *database.Session) error { return session.Script(l.base, statements) }); err != nil {
		l.Fatal(err)
	}
}

func (l *library) all() context.Context {
	return access.With(l.base, access.NewFullScope(ana, access.AdminRole))
}

func (l *library) only(reach access.Reach, permissions ...access.Permission) context.Context {
	var grants []access.Grant
	for _, permission := range permissions {
		grants = append(grants, access.Grant{Permission: permission, Reach: reach})
	}
	return access.With(l.base, access.NewScope(ana, access.MemberRole, grants))
}

func (l *library) create(ctx context.Context, kind, name string, linked record.Values) (string, error) {
	l.Helper()
	registry, err := module.Registry(ctx)
	if err != nil {
		l.Fatal(err)
	}
	entity, err := registry.Require("custom." + kind)
	if err != nil {
		l.Fatal(err)
	}
	return records.Create(ctx, entity, &records.Input{Values: record.Values{}, Custom: record.Values{"name": name}, Links: linked})
}

func (l *library) created(kind, name string, linked record.Values) string {
	l.Helper()
	id, err := l.create(l.all(), kind, name, linked)
	if err != nil {
		l.Fatal(err)
	}
	return id
}

func (l *library) remove(kind, id string) error {
	l.Helper()
	registry, err := module.Registry(l.all())
	if err != nil {
		l.Fatal(err)
	}
	return records.Delete(l.all(), registry.Find("custom."+kind), id)
}

func (l *library) values(statement string, arguments ...any) []string {
	l.Helper()
	found, err := database.All(l.base, l.db, database.Value[string], statement, arguments...)
	if err != nil {
		l.Fatal(err)
	}
	return found
}

func (l *library) refused(situation string, err error, code string) {
	l.Helper()
	if !fault.Is(err, code) {
		l.Errorf("%s: got %v, expected %s", situation, err, code)
	}
}

func fieldsOf(err error) []string {
	found := []string{}
	if err == nil {
		return found
	}
	for _, problem := range fault.From(err).Fields {
		found = append(found, problem.Field)
	}
	return found
}

func TestKeysOfObjectsHaveNoDigits(t *testing.T) {
	for key, valid := range map[string]bool{"book": true, "book_shelf": true, "book2": false, "Book": false, "": false, strings.Repeat("a", longestKey): true, strings.Repeat("a", longestKey+1): false} {
		if ValidKey(key) != valid {
			t.Errorf("%q: valid is %t", key, !valid)
		}
	}
}

func TestSidesOfARelationship(t *testing.T) {
	for cardinality, single := range map[Cardinality][2]bool{OneToOne: {true, true}, OneToMany: {false, true}, ManyToMany: {false, false}} {
		known := &Relationship{Key: "books", InverseKey: "shelf", FromType: "a", ToType: "b", Cardinality: cardinality}
		for index, end := range known.sides() {
			if end.single() != single[index] {
				t.Errorf("%s on the side %s: single is %t", cardinality, end.name(), end.single())
			}
		}
		if from, to := known.sides()[1].ends("source", "target"); from != "target" || to != "source" {
			t.Errorf("the inverse side links %s to %s", from, to)
		}
	}
}

func TestTitlesComeFromSimpleValues(t *testing.T) {
	for _, one := range []struct {
		value any
		title string
	}{{nil, ""}, {"  A  ", "A"}, {12, "12"}, {[]any{"a"}, ""}, {map[string]any{"a": 1}, ""}, {strings.Repeat("é", longestTitle+5), strings.Repeat("é", longestTitle)}} {
		if found := titleOf(one.value); found != one.title {
			t.Errorf("%v became %q", one.value, found)
		}
	}
}

func TestCustomRecords(t *testing.T) {
	l := open(t)
	for _, one := range []struct {
		name  string
		check func(*library)
	}{
		{"every active object has its permissions", activeObjectsHavePermissions},
		{"are created with their links", recordsAreCreatedWithLinks},
		{"a refused link creates nothing", refusedLinksCreateNothing},
		{"a side accepts as many links as its cardinality", cardinalityLimitsLinks},
		{"a required link cannot be removed", requiredLinksStay},
		{"are linked by who changes one and sees the other", linkingNeedsAccess},
		{"counts and lists follow the reader", relationsFollowTheReader},
		{"with dependents cannot be deleted", dependentsBlockDeletion},
		{"follow a change of the schema", schemaChangesAreSeen},
	} {
		t.Run(one.name, func(t *testing.T) { one.check(&library{t, l.db, l.base}) })
	}
}

func activeObjectsHavePermissions(l *library) {
	known, err := Permissions(l.base, l.db)
	if err != nil || len(known) != 3*len(Actions) || known[0].Permission != "custom.book.read" || known[len(known)-1].Permission != "custom.cover.archive" {
		l.Errorf("got %v, %v", known, err)
	}
	visible, err := listVisible(l.only(access.Own, "custom.shelf.read", "custom.gone.read"))
	if err != nil || len(visible) != 1 || visible[0].Key != "shelf" {
		l.Errorf("sees %+v, %v", visible, err)
	}
}

func recordsAreCreatedWithLinks(l *library) {
	shelf := l.created("shelf", "Novels", nil)
	book := l.created("book", "  Dom Casmurro ", record.Values{"shelf": shelf})
	if found := l.values("SELECT CONCAT(title, ' ', created_by) FROM custom_records WHERE id = ?", book); !slices.Equal(found, []string{"Dom Casmurro " + ana}) {
		l.Errorf("stored %v", found)
	}
	if found := l.values("SELECT CONCAT(relationship_id, ' ', from_id) FROM record_relations WHERE to_id = ?", book); !slices.Equal(found, []string{"holds " + shelf}) {
		l.Errorf("linked %v", found)
	}
	if found := l.values("SELECT event_type FROM domain_events WHERE record_id = ?", book); !slices.Equal(found, []string{"custom.book.created"}) {
		l.Errorf("the events are %v", found)
	}
}

func refusedLinksCreateNothing(l *library) {
	first, second := l.created("shelf", "First", nil), l.created("shelf", "Second", nil)
	before := l.values("SELECT id FROM custom_records ORDER BY id")
	for name, one := range map[string]struct {
		linked  record.Values
		refused string
	}{
		"without the required link":     {nil, "relations.shelf"},
		"with an empty list":            {record.Values{"shelf": []any{}}, "relations.shelf"},
		"with an unknown relation":      {record.Values{"shelf": first, "author": first}, "relations.author"},
		"with two on a single side":     {record.Values{"shelf": []any{first, second}}, "relations.shelf"},
		"with something else":           {record.Values{"shelf": first, "cited": 7}, "relations.cited"},
		"with a record of another kind": {record.Values{"shelf": first, "cited": []any{second}}, "relations.cited"},
		"with an invalid id":            {record.Values{"shelf": first, "cited": "x"}, "relations.cited"},
	} {
		if _, err := l.create(l.all(), "book", "Refused", one.linked); !slices.Contains(fieldsOf(err), one.refused) {
			l.Errorf("%s: got %v", name, err)
		}
	}
	if after := l.values("SELECT id FROM custom_records ORDER BY id"); !slices.Equal(before, after) {
		l.Errorf("a refusal left %d records of %d", len(after), len(before))
	}
}

func cardinalityLimitsLinks(l *library) {
	first, second := l.created("shelf", "One", nil), l.created("shelf", "Two", nil)
	book, other := l.created("book", "A", record.Values{"shelf": first}), l.created("book", "B", record.Values{"shelf": first})
	cover, spare := l.created("cover", "Red", nil), l.created("cover", "Blue", nil)
	link := func(kind, id, relation, target string) (bool, error) {
		return join(l.all(), "custom."+kind, id, relation, target, true)
	}
	_, err := link("shelf", second, "books", book)
	l.refused("a book on two shelves", err, "relation_limit_reached")
	if done, err := link("book", book, "cover", cover); err != nil || !done {
		l.Errorf("the first cover: %t, %v", done, err)
	}
	_, err = link("book", book, "cover", spare)
	l.refused("a second cover", err, "relation_limit_reached")
	_, err = link("cover", cover, "book", other)
	l.refused("a cover of two books", err, "relation_limit_reached")
	for index, expected := range []bool{true, false} {
		if done, err := link("book", book, "cited", other); err != nil || done != expected {
			l.Errorf("citing for the time %d: %t, %v", index+1, done, err)
		}
	}
	if found := l.values("SELECT event_type FROM domain_events WHERE record_id = ? AND event_type = 'record.linked'", book); len(found) != 2 {
		l.Errorf("announced %d links", len(found))
	}
	if _, err := l.create(l.all(), "cover", "Green", record.Values{"book": book}); !slices.Equal(fieldsOf(err), []string{"relations.book"}) {
		l.Errorf("creating a second cover: %v", err)
	}
}

func requiredLinksStay(l *library) {
	shelf := l.created("shelf", "Only", nil)
	book, cited := l.created("book", "A", record.Values{"shelf": shelf}), l.created("book", "B", record.Values{"shelf": shelf})
	for _, one := range [][3]string{{"custom.shelf", shelf, "books"}, {"custom.book", book, "shelf"}} {
		target := book
		if one[2] == "shelf" {
			target = shelf
		}
		_, err := join(l.all(), one[0], one[1], one[2], target, false)
		l.refused("through "+one[2], err, "relation_required")
	}
	if err := Link(l.all(), (&record.Entity{Type: "custom.book"}).Ref(book), "cited", cited); err != nil {
		l.Fatal(err)
	}
	for index, expected := range []bool{true, false} {
		if done, err := join(l.all(), "custom.book", cited, "cited_by", book, false); err != nil || done != expected {
			l.Errorf("removing for the time %d: %t, %v", index+1, done, err)
		}
	}
}

func linkingNeedsAccess(l *library) {
	shelf := l.created("shelf", "Shared", nil)
	book, cited := l.created("book", "A", record.Values{"shelf": shelf}), l.created("book", "B", record.Values{"shelf": shelf})
	cover := l.created("cover", "Red", nil)
	attempt := func(ctx context.Context, id, relation, target string) error {
		_, err := join(ctx, "custom.book", id, relation, target, true)
		return err
	}
	l.refused("who only reads", attempt(l.only(access.Organization, "custom.book.read"), book, "cited", cited), access.CodePermissionDenied)
	changing := l.only(access.Organization, "custom.book.read", "custom.book.update")
	l.refused("a target she does not read", attempt(changing, book, "cover", cover), "linked_record_not_found")
	l.refused("a target that does not exist", attempt(changing, book, "cited", clock.NewID()), "linked_record_not_found")
	l.refused("an unknown relation", attempt(changing, book, "author", cited), "relation_not_found")
	l.refused("a record that does not exist", attempt(changing, clock.NewID(), "cited", cited), "record_not_accessible")
	if err := attempt(changing, book, "cited", cited); err != nil {
		l.Errorf("who changes books: %v", err)
	}
}

func relationsFollowTheReader(l *library) {
	shelf := l.created("shelf", "Read", nil)
	first, second := l.created("book", "A", record.Values{"shelf": shelf}), l.created("book", "B", record.Values{"shelf": shelf})
	deleted := l.created("book", "C", record.Values{"shelf": shelf})
	l.run("UPDATE custom_records SET deleted_at = UTC_TIMESTAMP(6) WHERE id = '" + deleted + "'")
	info, err := relationsOf(l.all(), "custom.shelf", shelf)
	if err != nil || len(info) != 1 || info[0].Total == nil || *info[0].Total != 2 || !info[0].Readable || info[0].Required {
		l.Errorf("the relations are %+v, %v", info, err)
	}
	blind := l.only(access.Organization, "custom.shelf.read")
	if info, err := relationsOf(blind, "custom.shelf", shelf); err != nil || info[0].Total != nil || info[0].Readable {
		l.Errorf("who does not read books sees %+v, %v", info, err)
	}
	_, _, err = related(blind, "custom.shelf", shelf, "books", httpapi.Page{Number: 1, Size: 10})
	l.refused("listing books without reading them", err, access.CodePermissionDenied)
	page, total, err := related(l.all(), "custom.shelf", shelf, "books", httpapi.Page{Number: 2, Size: 1})
	if err != nil || total != 2 || len(page) != 1 || page[0].ID != first || *page[0].Title != "A" {
		l.Errorf("the second page after %s has %+v of %d, %v", second, page, total, err)
	}
}

func dependentsBlockDeletion(l *library) {
	shelf := l.created("shelf", "Full", nil)
	book := l.created("book", "A", record.Values{"shelf": shelf})
	cover := l.created("cover", "Red", record.Values{"book": book})
	err := l.remove("shelf", shelf)
	l.refused("a shelf with books", err, "record_has_relations")
	if err != nil && !strings.HasSuffix(err.Error(), ": Books") {
		l.Errorf("the refusal says %v", err)
	}
	if err := l.remove("book", book); err != nil {
		l.Fatalf("a book with a cover: %v", err)
	}
	if left := l.values("SELECT relationship_id FROM record_relations WHERE ? IN (from_id, to_id) OR ? IN (from_id, to_id)", book, cover); len(left) != 0 {
		l.Errorf("the links %v remain", left)
	}
	if err := l.remove("shelf", shelf); err != nil {
		l.Errorf("an empty shelf: %v", err)
	}
}

func schemaChangesAreSeen(l *library) {
	err := l.db.Transaction(l.base, func(ctx context.Context, tx *database.Tx) error {
		if _, err := database.Exec(l.base, tx, "UPDATE custom_objects SET is_active = FALSE WHERE id = 'cover'"); err != nil {
			return err
		}
		return Bump(l.base, tx)
	})
	if err != nil {
		l.Fatal(err)
	}
	registry, err := module.Registry(l.all())
	if err != nil {
		l.Fatal(err)
	}
	if registry.Find("custom.cover") != nil || registry.Find("custom.book").Relation("cover") != nil {
		l.Error("the disabled object is still known")
	}
	if registry.Find("custom.book").Relation("shelf") == nil {
		l.Error("the relation to an active object was lost")
	}
}
