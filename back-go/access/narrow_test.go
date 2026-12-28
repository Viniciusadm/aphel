package access

import "testing"

func TestNarrowedScopesRememberTheirOrigin(t *testing.T) {
	catalog := []Definition{{Permission: "people.read"}, {Permission: "people.delete"}}
	full := NewFullScope("u", AdminRole)
	narrowed := full.NarrowedFrom(catalog, func(permission Permission) bool { return permission == "people.read" }).ActingAs(PluginService, "probe")
	if !narrowed.Has("people.read") || narrowed.Has("people.delete") || narrowed.Plugin() != "probe" || narrowed.Automation() != "" {
		t.Errorf("%+v", narrowed)
	}
	if origin := narrowed.Origin(); !origin.Everything() || origin.Plugin() != "probe" {
		t.Errorf("%+v", origin)
	}
	through := narrowed.ThroughToken(Token{ID: "t", Allows: func(Permission) bool { return true }}, catalog)
	if through.Plugin() != "probe" || !through.Has("people.read") {
		t.Errorf("%+v", through)
	}
}
