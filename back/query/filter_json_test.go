package query

import (
	"aphel/payload"
	"encoding/json"
	"testing"
)

func TestStoredFiltersAndSorts(t *testing.T) {
	written := `{"op":"and","conditions":[{"field":"size","operator":"gt","value":1.5}]}`
	var filter Filter
	if err := json.Unmarshal([]byte(written), &filter); err != nil {
		t.Fatal(err)
	}
	again, err := json.Marshal(filter)
	if err != nil || string(again) != written {
		t.Error(string(again), err)
	}
	if json.Unmarshal([]byte(`{"op":"x"}`), &filter) == nil {
		t.Error("accepted")
	}
	var sorts []Sort
	if err := json.Unmarshal([]byte(`[{"field":"a"},{"field":"b","direction":"desc"}]`), &sorts); err != nil || sorts[0].Descending || !sorts[1].Descending {
		t.Error(sorts, err)
	}
	for _, wrong := range []string{`[{"field":"a","direction":"up"}]`, `[{"direction":"asc"}]`, `[{"field":"a","x":1}]`} {
		if json.Unmarshal([]byte(wrong), &sorts) == nil {
			t.Error(wrong)
		}
	}
}

func TestAnAggregateSortsAscendingUnlessAskedOtherwise(t *testing.T) {
	var asked Aggregate
	if err := payload.Decode([]byte(`{"record_type":"deals.deal","sort":[{"key":"count"},{"key":"owner_id","direction":"desc"}]}`), &asked); err != nil {
		t.Fatal(err)
	}
	if asked.Sort[0].Direction != Ascending || asked.Sort[1].Direction != Descending {
		t.Fatalf("unexpected directions: %+v", asked.Sort)
	}
}
