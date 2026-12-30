package services

import "testing"

func TestTasksReadTheirMarkers(t *testing.T) {
	service := Service{Audience: ForCustomers, Tasks: []string{"[IA] Conferir guia (3 dias)", "conferir guia", " ", "Enviar (urgente)", "Longe (900 dias)"}}
	found := service.Templates()
	if len(found) != 3 {
		t.Fatalf("%+v", found)
	}
	if first := found[0]; first.Key != "conferir_guia" || first.Title != "Conferir guia" || !first.ForAI || first.DueInDays == nil || *first.DueInDays != 3 {
		t.Errorf("%+v", first)
	}
	if found[1].Title != "Enviar (urgente)" || found[2].Title != "Longe (900 dias)" || found[2].DueInDays != nil {
		t.Errorf("%+v", found[1:])
	}
	if service.Serves(true) || !service.Serves(false) || !(&Service{Audience: ForBoth}).Serves(true) {
		t.Error("audience")
	}
}
