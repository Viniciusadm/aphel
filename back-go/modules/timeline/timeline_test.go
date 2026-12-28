package timeline

import (
	"testing"
	"time"

	"aphel/change"
	"aphel/contracts/timeline"
)

func TestEntriesAreShownOnceAndNewestFirst(t *testing.T) {
	start := time.Unix(1_700_000_000, 0).UTC()
	found := arranged([]timeline.Entry{
		{ID: "event:a", OccurredAt: start}, {ID: "note:b", OccurredAt: start.Add(time.Second)}, {ID: "event:c", OccurredAt: start}, {ID: "event:a", OccurredAt: start},
	})
	if len(found) != 3 || found[0].ID != "note:b" || found[1].ID != "event:c" || found[2].ID != "event:a" {
		t.Errorf("%+v", found)
	}
}

func TestOnlyWantedEntriesPastTheCursorRemain(t *testing.T) {
	start := time.Unix(1_700_000_000, 0).UTC()
	request := &timeline.Request{Subject: change.Ref{}, Kinds: []string{"note"}, Cursor: &timeline.Cursor{At: start, Item: "note:m"}}
	cases := map[*timeline.Entry]bool{
		{ID: "note:a", Kind: "note", OccurredAt: start}:                     true,
		{ID: "note:z", Kind: "note", OccurredAt: start}:                     false,
		{ID: "note:z", Kind: "note", OccurredAt: start.Add(-time.Second)}:   true,
		{ID: "note:a", Kind: "note", OccurredAt: start.Add(time.Second)}:    false,
		{ID: "event:a", Kind: "event", OccurredAt: start.Add(-time.Second)}: false,
	}
	for entry, wanted := range cases {
		if after(request, entry) != wanted {
			t.Errorf("%+v", entry)
		}
	}
}

func TestSourcesOnlyAnswerTheirOwnEntries(t *testing.T) {
	source := &timeline.Source{Key: "note", Kinds: []timeline.Kind{{Key: "note"}}}
	for _, entry := range []timeline.Entry{{ID: "email:1", Kind: "note"}, {ID: "note:a b", Kind: "note"}, {ID: "note:1", Kind: "email"}} {
		if belongs(source, &entry) {
			t.Errorf("%+v", entry)
		}
	}
	if !belongs(source, &timeline.Entry{ID: "note:1", Kind: "note"}) {
		t.Error("the entry of the source was refused")
	}
}

func TestExactEventsWinOverPrefixes(t *testing.T) {
	kinds := []timeline.Kind{{Key: "email", Prefixes: []string{"email."}}, {Key: "sent", Events: []string{"email.sent"}}}
	for event, wanted := range map[string]string{"email.sent": "sent", "email.read": "email", "deal.won": "event"} {
		if found := kindOfEvent(event, kinds); found != wanted {
			t.Errorf("%s: %s", event, found)
		}
	}
}
