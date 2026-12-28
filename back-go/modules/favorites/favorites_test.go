package favorites

import (
	"testing"

	"aphel/contracts/favorites"
)

func TestFavoriteShowsOnlyTheIDOfItsKind(t *testing.T) {
	title := "Lista"
	view := (&stored{target: target{favorites.Saved, "people.person", "v"}}).shown(&title)
	if view.RecordID != nil || *view.ViewID != "v" || !view.Available {
		t.Errorf("%+v", view)
	}
	if record := (&stored{target: target{favorites.Record, "people.person", "r"}}).shown(nil); record.Available || record.ViewID != nil || *record.RecordID != "r" {
		t.Errorf("%+v", record)
	}
}

func TestRequiredID(t *testing.T) {
	blank, broken, valid := " ", "x", " 01900000-0000-7000-8000-000000000001 "
	for _, written := range []*string{nil, &blank, &broken} {
		if _, err := requiredID(written, "view_id"); err == nil {
			t.Error("accepted")
		}
	}
	if id, err := requiredID(&valid, "view_id"); err != nil || id != "01900000-0000-7000-8000-000000000001" {
		t.Error(id, err)
	}
}
