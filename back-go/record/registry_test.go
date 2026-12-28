package record

import (
	"strings"
	"testing"

	"aphel/access"
	"aphel/database"
	"aphel/field"
)

func order() *Entity {
	return &Entity{Type: "order", Table: "orders", OwnerColumn: "owner_id", Read: "order.read", Fields: []Field{{Key: "name", Type: field.Text}}}
}

func TestRegisterRefusesBrokenEntities(t *testing.T) {
	for name, change := range map[string]func(*Entity){
		"type":            func(e *Entity) { e.Type = "Order" },
		"table":           func(e *Entity) { e.Table = "orders; drop" },
		"duplicated":      func(e *Entity) { e.Fields = append(e.Fields, e.Fields[0]) },
		"computed":        func(e *Entity) { e.Fields[0].Computed, e.Fields[0].Required = "1", true },
		"config":          func(e *Entity) { e.Fields[0].Config.Currency = "BRL" },
		"reference":       func(e *Entity) { e.References = []Reference{{Field: "nope", Target: "order"}} },
		"relation":        func(e *Entity) { e.Relations = []Relation{{Key: "lines", Target: "order"}} },
		"native multiple": func(e *Entity) { e.Fields[0].Type = field.MultiSelect },
	} {
		entity := order()
		change(entity)
		if _, err := NewRegistry(entity); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := NewRegistry(order(), order()); err == nil {
		t.Error("the same type was registered twice")
	}
}

func TestExtendAndSeen(t *testing.T) {
	registry, err := NewRegistry(order(), &Entity{Type: "account", Table: "accounts"})
	if err != nil {
		t.Fatal(err)
	}
	if all := registry.All(); all[0].Type != "account" || all[1].Type != "order" {
		t.Fatal("types are not sorted")
	}
	side := &Extension{Table: "loyalty_orders", RecordColumn: "order_id"}
	if err := registry.Extend(Addition{Type: "order", Module: "loyalty", SideTable: side, Fields: []Field{{Key: "points", Type: field.Number}}}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Extend(Addition{Type: "order", Module: "other", SideTable: side}); err == nil {
		t.Error("a module extended with the table of another")
	}
	if err := registry.Extend(Addition{Type: "nope", Module: "loyalty"}); err == nil {
		t.Error("an unknown type was extended")
	}
	without := registry.Seen(func(module string) bool { return module != "loyalty" }, nil)
	if !without.Find("order").Field("points").Unavailable || registry.Find("order").Field("points").Unavailable {
		t.Error("the view of a disabled module leaked or was not hidden")
	}
	if expression := registry.Find("order").Field("points").Expression("r"); expression != "(SELECT e.`points` FROM `loyalty_orders` e WHERE e.`order_id` = r.id)" {
		t.Errorf("got %s", expression)
	}
}

func TestIncludingKeepsTheOriginal(t *testing.T) {
	registry, _ := NewRegistry(order())
	extended := registry.Including(&Entity{Type: "custom.pet", Table: "custom_records"})
	if registry.Find("custom.pet") != nil || extended.Find("custom.pet") == nil || extended.Find("order") == nil {
		t.Fatal("the registry was changed or lost types")
	}
}

func TestRestrict(t *testing.T) {
	scope := &access.Scope{UserID: "u", TeamIDs: []string{"t"}}
	written := func(entity *Entity, visible access.Visibility) string {
		s := database.NewStatement("")
		entity.Restrict(s, scope, visible, "r")
		text, _, _ := strings.Cut(s.String(), "[]interface")
		return text
	}
	if text := written(order(), access.Visibility{Reach: access.Organization}); text != "" {
		t.Errorf("got %s", text)
	}
	own := written(order(), access.Visibility{Reach: access.Own, UserID: "u"})
	if own != " AND (1 = 0 OR r.`owner_id` = ?)" {
		t.Errorf("got %s", own)
	}
	unowned := order()
	unowned.OwnerColumn = ""
	if text := written(unowned, access.Visibility{Reach: access.Own, UserID: "u"}); text != " AND (1 = 0)" {
		t.Errorf("a type without owner must show nothing: %s", text)
	}
	if text := written(order(), access.Visibility{Reach: access.Own, UserID: "u", Shares: access.SharedToEdit}); !strings.Contains(text, "rs.access = 'edit'") || !strings.Contains(text, "rs.grantee_type = 'team'") {
		t.Errorf("got %s", text)
	}
	parted := order()
	parted.Partition = &Partition{Column: "kind", Value: "sale"}
	if text := written(parted, access.Visibility{Reach: access.Organization}); text != " AND r.`kind` = ?" {
		t.Errorf("got %s", text)
	}
}
