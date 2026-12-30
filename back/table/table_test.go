package table

import "testing"

func TestAbsentContentIsNull(t *testing.T) {
	type row struct {
		ID      string `db:"id,key"`
		Content any    `db:"content"`
		Listed  *[]int `db:"listed"`
		Written any    `db:"written"`
	}
	_, arguments, err := New[row]("rows").written(&row{ID: "1", Written: false}, func(column) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if arguments[1] != nil || arguments[2] != (*[]int)(nil) || arguments[3] != "false" {
		t.Errorf("%#v", arguments)
	}
}

func TestWrittenKeepsWhatCannotChange(t *testing.T) {
	type row struct {
		ID     string `db:"id,key"`
		Number int    `db:"number,fixed"`
		Title  string `db:"title"`
	}
	rows, known := New[row]("rows"), &row{ID: "1", Number: 7, Title: "a"}
	if created := rows.Written(known, true); len(created) != 2 || created["number"] != 7 || created["title"] != "a" {
		t.Errorf("created %v", created)
	}
	if updated := rows.Written(known, false); len(updated) != 1 || updated["title"] != "a" {
		t.Errorf("updated %v", updated)
	}
	if columns := rows.ColumnsOf("r"); columns != "r.`id`, r.`number`, r.`title`" && columns != "r.id, r.number, r.title" {
		t.Errorf("columns %s", columns)
	}
}
