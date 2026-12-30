package automations

import (
	"reflect"
	"testing"

	"aphel/access"
	"aphel/contracts/automation"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/automations/flow"
	"aphel/record"
)

func TestKeysFromNames(t *testing.T) {
	for name, expected := range map[string]string{
		"Aviso de Renovação": "aviso_de_renovacao", "2ª via": "automation_2_via", " -- ": "automation", "É já": "e_ja",
	} {
		if key := keyFrom(name); key != expected || !validKey.MatchString(key) {
			t.Error(name, key)
		}
	}
}

func TestErrorsOfSteps(t *testing.T) {
	for expected, err := range map[string]error{
		"internal error": fault.New(fault.Internal, "", "secret"),
		"taken: used":    fault.New(fault.Conflict, "taken", "used"),
		"bad (name: x)":  fault.Field("bad", "name", "x"),
		"plain":          fault.New(fault.Validation, "", "plain"),
	} {
		if message := stepError(err); message != expected {
			t.Error(message, expected)
		}
	}
	if transient(fault.New(fault.Validation, "", "x")) || !transient(fault.New(fault.RateLimited, "", "x")) {
		t.Error("transient")
	}
}

func TestReferencesTravelByKey(t *testing.T) {
	const id = "01900000-0000-7000-8000-000000000001"
	index := &keyIndex{keys: map[linkKind]map[string]string{toTag: {id: "vip"}, toSegment: {id: "good"}}}
	config := map[string]any{"tag_id": id, "stage_id": "zz"}
	swap(config, actionLinks, false, index.keyOf)
	if !reflect.DeepEqual(config, map[string]any{"tag": "vip", "stage_id": "zz"}) {
		t.Error(config)
	}
	back := func(kind linkKind, key string) string { return map[string]string{"vip": id}[key] }
	if missing := missingLinks(map[string]any{"tag": "vip", "stage": "a.b"}, actionLinks, back); !reflect.DeepEqual(missing, []string{"stage a.b"}) {
		t.Error(missing)
	}
	filter := map[string]any{"and": []any{map[string]any{"operator": "in_saved_filter", "value": id}}}
	if missing := swapSegments(filter, index.keyOf); len(missing) > 0 || filter["and"].([]any)[0].(map[string]any)["value"] != "good" {
		t.Error(filter, missing)
	}
	if found := idsWithin(map[string]any{"a": []any{"x", " " + id}}, "trigger"); !reflect.DeepEqual(found, [][2]string{{"trigger.a.1", id}}) {
		t.Error(found)
	}
}

func TestSecretFlagsComeFromTheInstalledVersion(t *testing.T) {
	actions := []*automation.Action{{Key: "call", Secrets: []string{"token"}}}
	step := func(config any) *flow.Definition {
		return &flow.Definition{Steps: []flow.Step{{ID: "a", Kind: flow.Action, Action: "call", Config: config}}}
	}
	fresh := step(nil)
	restoreFlags(actions, fresh, nil)
	again := step(map[string]any{})
	restoreFlags(actions, again, step(map[string]any{"token_configured": true}))
	if fresh.Steps[0].Settings()["token_configured"] != false || again.Steps[0].Settings()["token_configured"] != true {
		t.Error(fresh.Steps[0].Config, again.Steps[0].Config)
	}
}

func TestTriggersOnlyListenToTheirRecords(t *testing.T) {
	if !concerns("deals.deal", automation.RecordCreated, "deals.deal.created") || concerns("deals.deal", automation.RecordCreated, "people.person.created") {
		t.Error("record events")
	}
	if !concerns("deals.deal", automation.RecordUpdated, stageChanged) || !concerns("deals.deal", automation.RecordCreated, "deal.created") {
		t.Error("short events")
	}
}

func TestCreatedRecordsNeedTheirPermission(t *testing.T) {
	deal := &record.Entity{Type: "deals.deal", Table: "deals", Read: "deals.read", Create: "deals.create"}
	app, err := module.NewApp(module.Module{Key: "deals", Entities: []*record.Entity{deal}, Permissions: []access.Definition{{Permission: "deals.read"}, {Permission: "deals.create"}}})
	if err != nil {
		t.Fatal(err)
	}
	for kind, expected := range map[string]access.Permission{
		"custom.visit": "custom.visit.create", "legal.case": "legal.case.create", "deals.deal": "deals.create", "deals.other": "", "visit": "",
	} {
		if found := creation(app, kind); found != expected {
			t.Errorf("%s: %s", kind, found)
		}
	}
}
