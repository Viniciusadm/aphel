package customer_portal

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strings"

	"aphel/contracts/portal"
	"aphel/module"
)

const usualOrder = 100

var roleKey = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

type declaredRole struct {
	Key   any             `json:"key"`
	Label json.RawMessage `json:"label"`
}

type declaredSection struct {
	Island any             `json:"island"`
	Label  json.RawMessage `json:"label"`
	Roles  json.RawMessage `json:"roles"`
	Order  json.RawMessage `json:"order"`
	Icon   any             `json:"icon"`
	Slots  json.RawMessage `json:"slots"`
	Slot   any             `json:"slot"`
}

type entry struct {
	Key    string            `json:"key"`
	Label  map[string]string `json:"label"`
	Island string            `json:"island"`
	Icon   *string           `json:"icon"`

	roles  []string
	order  int
	slots  []string
	native *portal.Section
}

func labelOf(written json.RawMessage, key string) map[string]string {
	var label map[string]*string
	if json.Unmarshal(written, &label) != nil || label == nil {
		return map[string]string{"pt-BR": key}
	}
	found := map[string]string{}
	for language, text := range label {
		if text == nil {
			return map[string]string{"pt-BR": key}
		}
		found[language] = *text
	}
	return found
}

func listOf[T any](written json.RawMessage) []T {
	var items []json.RawMessage
	if json.Unmarshal(written, &items) != nil {
		return nil
	}
	var found []T
	for _, item := range items {
		var value T
		if string(item) != "null" && json.Unmarshal(item, &value) == nil {
			found = append(found, value)
		}
	}
	return found
}

func orderOf(written json.RawMessage) int {
	var order *int
	if json.Unmarshal(written, &order) != nil || order == nil {
		return usualOrder
	}
	return *order
}

func (d *declaredSection) island() (string, bool) {
	island, _ := d.Island.(string)
	return island, strings.Contains(island, ":")
}

func declarations(ctx context.Context, point string) ([]module.Contribution, []declaredSection, error) {
	contributed, err := module.Contributions(ctx, point)
	if err != nil {
		return nil, nil, err
	}
	declared := make([]declaredSection, len(contributed))
	for index, known := range contributed {
		if err := json.Unmarshal(known.Data, &declared[index]); err != nil {
			slog.WarnContext(ctx, "ignoring an invalid contribution", "point", point, "name", known.Name, "error", err)
		}
	}
	return contributed, declared, nil
}

func roles(ctx context.Context) ([]portal.Role, error) {
	found := []portal.Role{{Key: portal.AdminRole, Label: map[string]string{"pt-BR": "Administrador (vê tudo)", "en": "Administrator (sees everything)"}}}
	add := func(role portal.Role) {
		if roleKey.MatchString(role.Key) && !slices.ContainsFunc(found, func(known portal.Role) bool { return known.Key == role.Key }) {
			found = append(found, role)
		}
	}
	_, declared, err := declarations(ctx, portal.SectionPoint)
	if err != nil {
		return nil, err
	}
	for _, section := range declared {
		for _, role := range listOf[declaredRole](section.Roles) {
			key, _ := role.Key.(string)
			add(portal.Role{Key: key, Label: labelOf(role.Label, key)})
		}
	}
	native, err := module.Extensions[*portal.Section](ctx)
	for _, section := range native {
		for _, role := range section.Info.Roles {
			add(role)
		}
	}
	return found, err
}

func entries(ctx context.Context) ([]entry, error) {
	native, err := module.Extensions[*portal.Section](ctx)
	if err != nil {
		return nil, err
	}
	var found []entry
	for _, section := range native {
		info := section.Info
		added := entry{Key: info.Key, Label: info.Label, Island: info.Island, Icon: info.Icon, order: info.Order, native: section}
		for _, role := range info.Roles {
			added.roles = append(added.roles, role.Key)
		}
		found = append(found, added)
	}
	contributed, declared, err := declarations(ctx, portal.SectionPoint)
	if err != nil {
		return nil, err
	}
	for index, section := range declared {
		island, valid := section.island()
		if !valid {
			continue
		}
		name := contributed[index].Name
		added := entry{Key: name, Label: labelOf(section.Label, name), Island: island, order: orderOf(section.Order), slots: listOf[string](section.Slots)}
		if icon, given := section.Icon.(string); given {
			added.Icon = &icon
		}
		for _, role := range listOf[declaredRole](section.Roles) {
			if key, given := role.Key.(string); given {
				added.roles = append(added.roles, key)
			}
		}
		found = append(found, added)
	}
	slices.SortStableFunc(found, func(left, right entry) int {
		return cmp.Or(cmp.Compare(left.order, right.order), cmp.Compare(left.Key, right.Key))
	})
	return found, nil
}

func (e *entry) allows(role string) bool {
	return role == portal.AdminRole || len(e.roles) == 0 || slices.Contains(e.roles, role)
}

func visibleTo(role string, known []entry) []entry {
	visible := []entry{}
	for _, section := range known {
		if section.allows(role) {
			visible = append(visible, section)
		}
	}
	return visible
}

type slotIsland struct {
	order  int
	island string
}

func slotIslands(ctx context.Context) (map[string][]string, error) {
	_, declared, err := declarations(ctx, portal.SlotPoint)
	if err != nil {
		return nil, err
	}
	offered := map[string][]slotIsland{}
	for _, one := range declared {
		slot, named := one.Slot.(string)
		if island, valid := one.island(); named && valid {
			offered[slot] = append(offered[slot], slotIsland{orderOf(one.Order), island})
		}
	}
	found := map[string][]string{}
	for slot, islands := range maps.All(offered) {
		slices.SortFunc(islands, func(left, right slotIsland) int {
			return cmp.Or(cmp.Compare(left.order, right.order), cmp.Compare(left.island, right.island))
		})
		for _, one := range islands {
			found[slot] = append(found[slot], one.island)
		}
	}
	return found, nil
}
