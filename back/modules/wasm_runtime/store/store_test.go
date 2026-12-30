package store

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"aphel/clock"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/fault"
	"aphel/migrate"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/manifest"
)

type stage struct {
	*testing.T
	db  *database.DB
	ctx context.Context
}

func open(t *testing.T) *stage {
	t.Helper()
	db := databasetest.Open(t)
	if err := migrate.Apply(t.Context(), db, migrate.Kernel); err != nil {
		t.Fatal(err)
	}
	s := &stage{t, db, t.Context()}
	files, err := filepath.Glob("../migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, file := range files {
		written, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		s.run(string(written))
	}
	return s
}

func (s *stage) run(statements string) {
	s.Helper()
	if err := s.db.Session(s.ctx, func(session *database.Session) error { return session.Script(s.ctx, statements) }); err != nil {
		s.Fatal(err)
	}
}

func (s *stage) must(err error) {
	s.Helper()
	if err != nil {
		s.Fatal(err)
	}
}

func (s *stage) together(work func(ctx context.Context, tx *database.Tx) error) {
	s.Helper()
	s.must(s.db.Transaction(s.ctx, work))
}

func (s *stage) install(keys ...string) {
	s.Helper()
	s.together(func(ctx context.Context, tx *database.Tx) error {
		for _, key := range keys {
			if err := Save(s.ctx, tx, packageOf(s.T, key, ""), nil, nil); err != nil {
				return err
			}
		}
		return nil
	})
}

func packageOf(t *testing.T, key, more string, files ...bundle.File) *bundle.Package {
	t.Helper()
	parsed, err := manifest.Parse("key = \"" + key + "\"\nname = \"" + key + "\"\nversion = \"1.0.0\"\napi = 1\n" + more)
	if err != nil {
		t.Fatal(err)
	}
	return &bundle.Package{Manifest: parsed, Checksum: "c1", Files: files}
}

func TestStoredState(t *testing.T) {
	s := open(t)
	s.install("a", "b")
	for _, one := range []struct {
		name  string
		check func(*stage)
	}{
		{"counters never overflow nor lose a count", countersAreExact},
		{"items belong to their plugin and collection", itemsAreSeparate},
		{"a plugin keeps its settings and state over a new version", newVersionsKeepSettings},
		{"an effect is recorded, sent and completed once", effectsHappenOnce},
		{"an execution is recorded once by its source", executionsAreRecordedOnce},
		{"a query is started once and keeps its answer", queriesStartOnce},
		{"a module is released by its last holder", modulesAreReleased},
		{"a failed resource keeps what was applied", failedResourcesKeepTheApplied},
		{"system roles receive what they may do with an entity", systemRolesReceiveEntities},
		{"only active users are found", activeUsersAreFound},
	} {
		t.Run(one.name, func(t *testing.T) { one.check(&stage{t, s.db, t.Context()}) })
	}
}

func countersAreExact(s *stage) {
	increment := func(item string, delta int64) (int64, error) {
		return Increment(s.ctx, s.db, "a", "counters", item, delta)
	}
	for _, step := range []struct{ delta, expected int64 }{{5, 5}, {-7, -2}, {0, -2}} {
		if next, err := increment("one", step.delta); err != nil || next != step.expected {
			s.Errorf("adding %d: %d, %v", step.delta, next, err)
		}
	}
	for item, limit := range map[string]int64{"top": math.MaxInt64, "bottom": math.MinInt64} {
		if next, err := increment(item, limit); err != nil || next != limit {
			s.Errorf("the %s: %d, %v", item, next, err)
		}
	}
	for item, delta := range map[string]int64{"top": 1, "bottom": -1} {
		if _, err := increment(item, delta); fault.From(err).Kind != fault.Validation {
			s.Errorf("beyond the %s: %v", item, err)
		}
	}
	for item, value := range map[string]any{"text": "x", "fraction": 1.5, "nothing": nil} {
		s.must(Set(s.ctx, s.db, "a", "counters", item, value))
		if _, err := increment(item, 1); !fault.Is(err, codeNotCounter) {
			s.Errorf("the %s was counted: %v", item, err)
		}
	}
	var workers sync.WaitGroup
	var counted atomic.Int64
	for range 4 {
		workers.Go(func() {
			for range 5 {
				if _, err := increment("shared", 1); err == nil {
					counted.Add(1)
				} else if !fault.Is(err, fault.CodeConcurrent) {
					s.Error(err)
				}
			}
		})
	}
	workers.Wait()
	if next, err := increment("shared", 0); err != nil || next != counted.Load() {
		s.Errorf("counted %d of %d, %v", next, counted.Load(), err)
	}
}

func itemsAreSeparate(s *stage) {
	for _, known := range [][3]string{{"a", "notes", "2"}, {"a", "notes", "1"}, {"a", "other", "1"}, {"b", "notes", "1"}} {
		s.must(Set(s.ctx, s.db, known[0], known[1], known[2], known))
	}
	found, err := Items(s.ctx, s.db, "a", "notes", 10)
	if err != nil || len(found) != 2 || found[0].ID != "1" || found[1].ID != "2" {
		s.Errorf("found %+v, %v", found, err)
	}
	if added, err := SetIfAbsent(s.ctx, s.db, "a", "notes", "1", "again"); err != nil || added {
		s.Errorf("replaced a known item: %t, %v", added, err)
	}
	s.must(Remove(s.ctx, s.db, "a", "notes", "1"))
	if left, err := Get(s.ctx, s.db, "a", "notes", "1"); err != nil || left != nil {
		s.Errorf("the removed item is %+v, %v", left, err)
	}
	if left, err := Get(s.ctx, s.db, "b", "notes", "1"); err != nil || left == nil {
		s.Errorf("the item of another plugin is %+v, %v", left, err)
	}
}

func newVersionsKeepSettings(s *stage) {
	settings := "[[settings]]\nkey = \"days\"\nlabel = \"Days\"\ntype = \"number\"\ndefault = 3\n[[settings]]\nkey = \"mode\"\nlabel = \"Mode\"\ntype = \"text\"\ndefault = \"x\"\n" +
		"[[settings]]\nkey = \"token\"\nlabel = \"Token\"\ntype = \"secret\"\n"
	first := packageOf(s.T, "kept", settings, bundle.File{Path: "web/old.js", Content: []byte{}}, bundle.File{Path: "backend.wasm", Content: []byte("wasm")})
	second := packageOf(s.T, "kept", settings, bundle.File{Path: "web/new.js", Content: []byte("x")})
	second.Checksum = "c2"
	s.together(func(ctx context.Context, tx *database.Tx) error {
		if err := Save(s.ctx, tx, first, nil, new("office")); err != nil {
			return err
		}
		if err := SetSettings(s.ctx, tx, "kept", map[string]any{"days": 9, "token": "leaked"}); err != nil {
			return err
		}
		return SetEnabled(s.ctx, tx, "kept", false)
	})
	if code, err := Backend(s.ctx, s.db, "kept"); err != nil || string(code) != "wasm" {
		s.Errorf("the backend is %q, %v", code, err)
	}
	s.together(func(ctx context.Context, tx *database.Tx) error { return Save(s.ctx, tx, second, nil, nil) })
	found, err := Find(s.ctx, s.db, "kept")
	if err != nil || found.Enabled || found.Checksum != "c2" || found.Pack != nil {
		s.Fatalf("found %+v, %v", found, err)
	}
	effective := found.EffectiveSettings()
	if _, leaked := effective["token"]; leaked || len(effective) != 2 || effective["mode"] != "x" || effective["days"] == effective["mode"] {
		s.Errorf("the settings are %v", effective)
	}
	files, err := FilesUnder(s.ctx, s.db, "kept", "web")
	if err != nil || len(files) != 1 || files[0].Path != "web/new.js" {
		s.Errorf("the files are %v, %v", files, err)
	}
	if code, err := Backend(s.ctx, s.db, "kept"); err != nil || code != nil {
		s.Errorf("the backend of the old version stayed: %q, %v", code, err)
	}
	if served, err := File(s.ctx, s.db, "kept", "web/new.js"); err != nil || served != nil {
		s.Errorf("a disabled plugin serves %v, %v", served, err)
	}
	before, err := Version(s.ctx, s.db)
	s.must(err)
	s.together(func(ctx context.Context, tx *database.Tx) error { return Bump(s.ctx, tx) })
	if after, err := Version(s.ctx, s.db); err != nil || after != before+1 {
		s.Errorf("the version went from %d to %d, %v", before, after, err)
	}
}

func effectsHappenOnce(s *stage) {
	effect := &Effect{ID: clock.NewID(), Plugin: "a", ExecutionID: clock.NewID(), Key: "mail", Command: json.RawMessage(`{"to": "x"}`)}
	repeated := *effect
	repeated.ID = clock.NewID()
	s.together(func(ctx context.Context, tx *database.Tx) error {
		for index, one := range []*Effect{effect, &repeated} {
			if count, err := LockedEffectCount(s.ctx, tx, "a", effect.ExecutionID); err != nil || int(count) != index {
				s.Errorf("counted %d before the effect %d, %v", count, index, err)
			}
			if added, err := InsertEffect(s.ctx, tx, one); err != nil || added != (index == 0) {
				s.Errorf("the effect %d: %t, %v", index, added, err)
			}
			if index == 0 {
				if err := CountEffect(s.ctx, tx, "a", effect.ExecutionID); err != nil {
					return err
				}
			}
		}
		known, err := LockEffect(s.ctx, tx, "a", effect.ExecutionID, "mail")
		if err == nil && known.ID != effect.ID {
			s.Errorf("the key belongs to %s", known.ID)
		}
		return err
	})
	for _, expected := range []bool{true, false} {
		if claimed, err := ClaimSending(s.ctx, s.db, effect.ID); err != nil || claimed != expected {
			s.Errorf("claimed %t, %v", claimed, err)
		}
	}
	s.must(FailEffect(s.ctx, s.db, effect.ID, "refused"))
	s.must(CompleteEffect(s.ctx, s.db, effect.ID, map[string]any{"id": 1}))
	s.must(CompleteEffect(s.ctx, s.db, effect.ID, nil))
	if result, err := EffectResult(s.ctx, s.db, "a", effect.ID); err != nil || string(result) != `{"id": 1}` {
		s.Errorf("the result is %s, %v", result, err)
	}
	if result, err := EffectResult(s.ctx, s.db, "b", effect.ID); err != nil || result != nil {
		s.Errorf("another plugin read %s, %v", result, err)
	}
	if known, err := FindEffect(s.ctx, s.db, effect.ID); err != nil || known.Status != Completed {
		s.Errorf("the effect is %+v, %v", known, err)
	}
	if _, err := FindEffect(s.ctx, s.db, clock.NewID()); err == nil {
		s.Error("an unknown effect was found")
	}
}

func executionsAreRecordedOnce(s *stage) {
	started := &Execution{ID: clock.NewID(), Plugin: "a", Source: "event:1"}
	for _, expected := range []bool{true, false} {
		if added, err := RecordExecution(s.ctx, s.db, started); err != nil || added != expected {
			s.Errorf("recorded %t, %v", added, err)
		}
		started.ID = clock.NewID()
	}
	if known, err := KnownSources(s.ctx, s.db, "a", []string{"event:1", "event:2"}); err != nil || !slices.Equal(known, []string{"event:1"}) {
		s.Errorf("known %v, %v", known, err)
	}
	if known, err := KnownSources(s.ctx, s.db, "b", []string{"event:1"}); err != nil || len(known) != 0 {
		s.Errorf("another plugin knows %v, %v", known, err)
	}
	known, err := ExecutionOf(s.ctx, s.db, "a", "event:1")
	if err != nil || known.Status != Pending || string(known.Input) != "{}" {
		s.Fatalf("the execution is %+v, %v", known, err)
	}
	s.must(CompleteExecution(s.ctx, s.db, known.ID))
	if known, err := ExecutionOf(s.ctx, s.db, "a", "event:1"); err != nil || known.Status != Completed {
		s.Errorf("the execution is %+v, %v", known, err)
	}
}

func queriesStartOnce(s *stage) {
	asked := &Query{Plugin: "a", ExecutionID: clock.NewID(), Operation: "people.find", InputHash: strings.Repeat("a", 64)}
	hash := strings.Repeat("b", 64)
	for _, expected := range []bool{true, false} {
		if started, err := asked.Start(s.ctx, s.db, hash); err != nil || started != expected {
			s.Errorf("started %t, %v", started, err)
		}
	}
	s.must(asked.Complete(s.ctx, s.db, []int{1}))
	if found, err := asked.Find(s.ctx, s.db); err != nil || found.Status != Completed || string(found.Output) != "[1]" || found.Authority != hash {
		s.Errorf("completed %+v, %v", found, err)
	}
	s.must(asked.Fail(s.ctx, s.db))
	if found, err := asked.Find(s.ctx, s.db); err != nil || found.Status != failed || found.Output != nil {
		s.Errorf("failed %+v, %v", found, err)
	}
}

func modulesAreReleased(s *stage) {
	s.install("first", "second")
	s.must(Hold(s.ctx, s.db, "first", "notes", true))
	s.must(Hold(s.ctx, s.db, "second", "notes", false))
	if before, err := EnabledBeforeOthers(s.ctx, s.db, "notes", "second"); err != nil || before == nil || !*before {
		s.Errorf("before the second holder: %v, %v", before, err)
	}
	if before, err := EnabledBeforeOthers(s.ctx, s.db, "deals", "second"); err != nil || before != nil {
		s.Errorf("a module nobody holds: %v, %v", before, err)
	}
	if enabled, left, err := Release(s.ctx, s.db, "first", "notes"); err != nil || enabled == nil || !*enabled || left != 1 {
		s.Errorf("the first release: %v with %d left, %v", enabled, left, err)
	}
	if enabled, left, err := Release(s.ctx, s.db, "second", "notes"); err != nil || enabled == nil || *enabled || left != 0 {
		s.Errorf("the last release: %v with %d left, %v", enabled, left, err)
	}
	if enabled, left, err := Release(s.ctx, s.db, "second", "notes"); err != nil || enabled != nil || left != 0 {
		s.Errorf("releasing again: %v with %d left, %v", enabled, left, err)
	}
}

func failedResourcesKeepTheApplied(s *stage) {
	s.together(func(ctx context.Context, tx *database.Tx) error {
		return SavePack(s.ctx, tx, &Pack{Key: "office", Name: "Office", Version: "1.0.0"}, map[string]any{}, nil)
	})
	saved := SavedResource{Pack: "office", Key: "menu", Kind: "record", ResourceID: new("r1"), Mode: "seed", DataHash: "h1", Applied: map[string]any{"a": "b"}, Status: "applied"}
	s.must(SavePackResource(s.ctx, s.db, &saved))
	s.must(SavePackResource(s.ctx, s.db, &SavedResource{Pack: "office", Key: "menu", Kind: "record", Mode: "seed", DataHash: "h2", Status: "failed", Error: "refused"}))
	found, err := PackResources(s.ctx, s.db, "office")
	if err != nil {
		s.Fatal(err)
	}
	menu := found["menu"]
	applied, _ := menu.Applied.(map[string]any)
	if menu.Status != "failed" || menu.DataHash != "h1" || menu.ResourceID == nil || *menu.ResourceID != "r1" || applied["a"] != "b" {
		s.Errorf("the failed resource is %+v", menu)
	}
	s.must(SavePackResource(s.ctx, s.db, &SavedResource{Pack: "office", Key: "menu", Kind: "record", Mode: "seed", DataHash: "h2", Status: "applied"}))
	if found, err := PackResources(s.ctx, s.db, "office"); err != nil || found["menu"].DataHash != "h2" {
		s.Errorf("applied again as %+v, %v", found["menu"], err)
	}
}

func systemRolesReceiveEntities(s *stage) {
	s.run("INSERT INTO roles (id, `key`, name, is_system) VALUES ('manager', 'manager', 'Manager', TRUE), ('member', 'member', 'Member', TRUE), ('admin', 'admin', 'Admin', TRUE), ('own', 'clerk', 'Clerk', FALSE)")
	for _, expected := range []int64{7, 0} {
		s.together(func(ctx context.Context, tx *database.Tx) error {
			added, err := GrantEntityToSystemRoles(s.ctx, tx, "blog.post", "team")
			if added != expected {
				s.Errorf("granted %d", added)
			}
			return err
		})
	}
	if found, err := RolePermissions(s.ctx, s.db, "member"); err != nil || !slices.Equal(found, []string{"blog.post.read"}) {
		s.Errorf("the member may %v, %v", found, err)
	}
	if found, err := RolePermissions(s.ctx, s.db, "own"); err != nil || len(found) != 0 {
		s.Errorf("a role of the organization may %v, %v", found, err)
	}
}

func activeUsersAreFound(s *stage) {
	s.run("INSERT INTO users (id, email, display_name, status, role_id) VALUES ('u1', 'ana@x', 'Ana', 'active', 'member'), ('u2', 'bia_100%@x', 'Bia', 'active', 'manager'), ('u3', 'leo@x', 'Leo', 'deactivated', 'member');" +
		"INSERT INTO teams (id, name) VALUES ('t2', 'Support'), ('t1', 'Sales'); INSERT INTO team_memberships (team_id, user_id) VALUES ('t2', 'u1'), ('t1', 'u1')")
	for name, one := range map[string]struct {
		wanted UserQuery
		found  []string
	}{
		"everyone": {UserQuery{}, []string{"u1", "u2"}}, "a percent sign": {UserQuery{Search: new(" 0% ")}, []string{"u2"}}, "an underscore": {UserQuery{Search: new("n_")}, nil},
		"a role": {UserQuery{Role: new("member")}, []string{"u1"}}, "a team": {UserQuery{TeamID: new("t1")}, []string{"u1"}},
		"ids": {UserQuery{IDs: []string{"u2", "u3"}}, []string{"u2"}}, "a page": {UserQuery{Page: new(uint32(2)), PerPage: new(uint32(1))}, []string{"u2"}},
	} {
		page, err := Users(s.ctx, s.db, &one.wanted)
		if err != nil {
			s.Errorf("%s: %v", name, err)
			continue
		}
		var found []string
		for _, user := range page.Data {
			found = append(found, user.ID)
		}
		if !slices.Equal(found, one.found) {
			s.Errorf("%s: found %v", name, found)
		}
	}
	page, err := Users(s.ctx, s.db, &UserQuery{IDs: []string{"u1"}})
	if err != nil || !slices.Equal(page.Data[0].Teams, []TeamRef{{"t1", "Sales"}, {"t2", "Support"}}) {
		s.Errorf("the teams are %+v, %v", page, err)
	}
	if _, err := Users(s.ctx, s.db, &UserQuery{Search: new(strings.Repeat("é", longestSearch+1))}); fault.From(err).Kind != fault.Validation {
		s.Errorf("a long search: %v", err)
	}
	if _, err := DefaultInstaller(s.ctx, s.db); !fault.Is(err, CodeInstallerMissing) {
		s.Errorf("without an administrator: %v", err)
	}
	s.run("INSERT INTO users (id, email, display_name, status, role_id, joined_at) VALUES ('a2', 'a2@x', 'A2', 'active', 'admin', '2021-01-01'), ('a1', 'a1@x', 'A1', 'active', 'admin', '2022-01-01'), ('a0', 'a0@x', 'A0', 'deactivated', 'admin', '2020-01-01')")
	if installer, err := DefaultInstaller(s.ctx, s.db); err != nil || installer != "a2" {
		s.Errorf("the installer is %s, %v", installer, err)
	}
}
