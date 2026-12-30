package httpapi

import (
	"net/http/httptest"
	"testing"

	"aphel/clock"
)

type shade string

func (shade) Choices() []string { return []string{"dark", "light"} }

func TestQueriesOnlyTakeDeclaredChoices(t *testing.T) {
	type wanted struct {
		Shade *shade `query:"shade"`
	}
	if found, err := Query[wanted](httptest.NewRequest("GET", "/?shade=dark", nil)); err != nil || *found.Shade != "dark" {
		t.Error(found, err)
	}
	if _, err := Query[wanted](httptest.NewRequest("GET", "/?shade=x", nil)); err == nil || err.Error() != "Failed to deserialize query string: shade: unknown variant `x`, expected `dark` or `light`" {
		t.Error(err)
	}
}

func TestQueriesReadDays(t *testing.T) {
	type wanted struct {
		From *clock.Day `query:"from"`
	}
	if found, err := Query[wanted](httptest.NewRequest("GET", "/?from=2026-10-05", nil)); err != nil || found.From.String() != "2026-10-05" {
		t.Error(found, err)
	}
	if _, err := Query[wanted](httptest.NewRequest("GET", "/?from=2026-13-05", nil)); err == nil || err.Error() != "Failed to deserialize query string: from: input is out of range" {
		t.Error(err)
	}
}
