package org_export

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aphel/fault"
	"aphel/field"
)

func sample(t *testing.T, alter func(*manifest)) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "backup.zip")
	file, err := newArchive(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.add(packageFile, "config_package", 1, nil); err != nil {
		t.Fatal(err)
	}
	if err := file.start(recordPath("people.person"), recordsEntry, "people.person"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		if err := file.line(row{"id": id, "row": row{"note": "<&>"}}); err != nil {
			t.Fatal(err)
		}
	}
	if count := file.end(); count != 2 {
		t.Error(count)
	}
	content := manifest{Format: format, FormatVersion: formatVersion, Entries: file.entries}
	alter(&content)
	if err := file.finish(content); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTheArchiveIsReadBack(t *testing.T) {
	opened, err := openArchive(sample(t, func(*manifest) {}))
	if err != nil {
		t.Fatal(err)
	}
	defer opened.close()
	if _, err := opened.manifest(); err != nil {
		t.Fatal(err)
	}
	var ids []any
	if err := opened.rows(recordPath("people.person"), func(line row) error { ids = append(ids, line["id"]); return nil }); err != nil || len(ids) != 2 {
		t.Error(ids, err)
	}
	if err := opened.rows("absent.jsonl", func(row) error { t.Error("visited"); return nil }); err != nil {
		t.Error(err)
	}
}

func TestAnInvalidArchiveIsRefused(t *testing.T) {
	broken := filepath.Join(t.TempDir(), "broken.zip")
	if err := os.WriteFile(broken, []byte("nothing"), privateFile); err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{
		"not a zip":      broken,
		"another format": sample(t, func(m *manifest) { m.Format = "other" }),
		"newer":          sample(t, func(m *manifest) { m.FormatVersion = 9 }),
		"changed":        sample(t, func(m *manifest) { m.Entries[1].Checksum = "x" }),
		"missing entry":  sample(t, func(m *manifest) { m.Entries[1].Path = "x" }),
	}
	for name, path := range paths {
		if _, err := inspect(path); !fault.Is(err, codeInvalid) {
			t.Error(name, err)
		}
	}
}

func TestRowsAreMappedToTheDestination(t *testing.T) {
	m := mapper{
		users: map[string]string{"old": "new"}, owner: "owner", config: map[configKind]map[string]string{tag: {"t1": "t2"}},
		report: &report{Warnings: map[string]uint64{}, Skipped: map[string]uint64{}},
	}
	table := &shape{name: "taggings", columns: []column{
		{name: "id"}, {name: "created_by"}, {name: "owner_id", nullable: true}, {name: "tag_id"}, {name: "total", generated: true}, {name: "stage_id", nullable: true},
	}}
	mapped := m.row(table, row{"id": "1", "created_by": "gone", "owner_id": "gone", "tag_id": "t1", "total": 1, "stage_id": "s"})
	written, _ := json.Marshal(mapped)
	if string(written) != `{"created_by":"owner","id":"1","owner_id":null,"stage_id":null,"tag_id":"t2"}` {
		t.Error(string(written))
	}
	if m.row(table, row{"id": "2", "tag_id": "unknown"}) != nil || m.report.Skipped["taggings"] != 1 {
		t.Error("a row without its tag was kept")
	}
}

func TestValuesAreBoundByColumnKind(t *testing.T) {
	for _, known := range []struct {
		kind            string
		value, expected any
	}{
		{"datetime", "2026-01-02T03:04:05.000006Z", "2026-01-02 03:04:05.000006"},
		{"json", "text", `"text"`},
		{"json", nil, nil},
		{"decimal", "10.50", "10.50"},
		{"int", json.Number("7"), "7"},
		{"tinyint", true, true},
	} {
		if bound, err := (&column{kind: known.kind}).bound(known.value); err != nil || bound != known.expected {
			t.Error(known, bound, err)
		}
	}
}

func TestANumberOfAnArchiveIsAcceptedByItsField(t *testing.T) {
	var line row
	if err := decode(strings.NewReader(`{"amount": 1500.5}`), &line); err != nil {
		t.Fatal(err)
	}
	amount := &field.Definition{Type: field.Currency}
	parsed, err := amount.Parse(written(line["amount"]))
	if err != nil || fmt.Sprint(parsed) != "1500.5" {
		t.Errorf("got %v, %v", parsed, err)
	}
}

func TestAPersonalTemplateFollowsItsOwner(t *testing.T) {
	r := &restoring{mapper: mapper{
		users: map[string]string{"old": "new"}, owner: "admin",
		report: &report{Warnings: map[string]uint64{}, Skipped: map[string]uint64{}},
	}}
	table := &shape{name: templatesTable, columns: []column{{name: "id"}, {name: "owner_id", nullable: true}, {name: "owner_key"}, {name: "scope"}}}
	known := &dataset{table: templatesTable}
	kept := r.prepare(known, table, row{"id": "1", "owner_id": "old", "owner_key": "old", "scope": "personal"})
	if kept["owner_id"] != "new" || kept["owner_key"] != "new" {
		t.Errorf("the template did not follow its owner: %v", kept)
	}
	if r.prepare(known, table, row{"id": "2", "owner_id": "gone", "owner_key": "gone", "scope": "personal"}) != nil || r.report.Skipped[templatesTable] != 1 {
		t.Error("a template of someone who was not restored was kept")
	}
}
