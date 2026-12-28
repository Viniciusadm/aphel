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
