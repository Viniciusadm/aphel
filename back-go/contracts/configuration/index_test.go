package configuration

import (
	"testing"
	"time"
)

func TestIndex(t *testing.T) {
	const id = "0199d6f0-0000-7000-8000-000000000001"
	index := &Index{map[string]map[string]string{"team": {id: "sales"}}, map[string]map[string]string{"team": {"sales": id}}}
	if index.Key("team", id) != "sales" || index.KeyOr("team", "x") != "x" || index.ID("team", "sales") != id {
		t.Error("wrong index")
	}
	run := &Run{Applied: NewApplied(time.Time{})}
	run.Applied.Resolve("team", "new", "7")
	if index.Resolve(run, "team", "new") != "7" || index.Resolve(run, "team", "sales") != id || index.Resolve(run, "team", "other") != "" {
		t.Error("wrong resolution")
	}
	known := &KnownKeys{index, map[string]map[string]bool{"team": {"new": true}}}
	if !known.Holds("team", "new") || !known.Holds("team", "sales") || known.Holds("team", "other") {
		t.Error("wrong known keys")
	}
}
