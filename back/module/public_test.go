package module

import (
	"testing"

	"aphel/change"
)

func TestCustomObjectsHavePublicEvents(t *testing.T) {
	app, err := NewApp(Module{Key: "kernel", Required: true, Public: []change.PublicEvent{{Type: "organization.updated"}}})
	if err != nil {
		t.Fatal(err)
	}
	for kind, expected := range map[string]string{
		"organization.updated":   "organization.updated",
		"kernel.thing.updated":   "",
		"custom.vehicle.updated": "custom.<key>.updated",
		"custom.vehicle.sold":    "",
		"custom..updated":        "",
		"updated":                "",
	} {
		if found, _ := app.PublicEvent(kind); found.Type != expected {
			t.Errorf("%s: got %q, want %q", kind, found.Type, expected)
		}
	}
}
