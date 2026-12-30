package setup

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/database"
	"aphel/fault"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/store"
	"aphel/permissions"
)

const codePresetUnknown = "plugin_role_preset_unknown"

type GrantReport struct {
	Created []string `json:"created_roles"`
	Granted int64    `json:"granted"`
}

type GrantStatus struct {
	Role       string   `json:"role"`
	Label      *string  `json:"label"`
	Preset     bool     `json:"preset"`
	RoleExists bool     `json:"role_exists"`
	Expected   int      `json:"expected"`
	Granted    int      `json:"granted"`
	Missing    []string `json:"missing"`
}

func preset(plugin *manifest.Manifest, key string) *manifest.RolePreset {
	at := slices.IndexFunc(plugin.RolePresets, func(known manifest.RolePreset) bool { return known.Key == key })
	if at < 0 {
		return nil
	}
	return &plugin.RolePresets[at]
}

func SelectedPresets(plugin *manifest.Manifest, selected []string) ([]string, error) {
	var unknown []fault.Violation
	for index, key := range selected {
		if preset(plugin, key) == nil {
			unknown = append(unknown, fault.Violation{Field: fmt.Sprintf("role_presets[%d]", index), Message: "is not a role preset of this plugin"})
		}
	}
	if len(unknown) > 0 {
		refused := fault.Fields("unknown role presets", unknown...)
		refused.Code = codePresetUnknown
		return nil, refused
	}
	chosen := slices.Sorted(slices.Values(selected))
	return slices.Compact(chosen), nil
}

func permissionsOwner(plugin string) string { return "plugin:" + plugin }

func tidied(text *string) *string {
	if text == nil || strings.TrimSpace(*text) == "" {
		return nil
	}
	trimmed := strings.TrimSpace(*text)
	return &trimmed
}

func RegisterPermissions(ctx context.Context, tx *database.Tx, plugin *manifest.Manifest, active bool) error {
	wanted := make([]permissions.Registration, len(plugin.Permissions))
	for index, declared := range plugin.Permissions {
		if !access.Permission(declared.Key).Valid() {
			return invalid("invalid permission %s", declared.Key)
		}
		wanted[index] = permissions.Registration{
			Permission: access.Permission(declared.Key), Label: declared.Label, Description: declared.Description, Area: tidied(declared.Area),
			Roles: declared.GrantTo, Replaces: declared.Replaces, Follows: declared.Follows, Needs: declared.Needs,
		}
	}
	return permissions.Replace(ctx, tx, permissionsOwner(plugin.Key), wanted, active)
}

func Grant(ctx context.Context, tx *database.Tx, plugin *manifest.Manifest, presets []string) (*GrantReport, error) {
	report := &GrantReport{Created: []string{}}
	for _, key := range presets {
		if chosen := preset(plugin, key); chosen != nil {
			created, err := store.CreateRole(ctx, tx, chosen.Key, chosen.Label)
			if err != nil {
				return nil, err
			}
			if created {
				report.Created = append(report.Created, key)
			}
		}
	}
	roles := map[string]*string{}
	for _, wanted := range plugin.Grants() {
		role, known := roles[wanted.Role]
		if !known {
			var err error
			if role, err = store.RoleID(ctx, tx, wanted.Role); err != nil {
				return nil, err
			}
			roles[wanted.Role] = role
		}
		if role == nil {
			continue
		}
		granted, err := store.Grant(ctx, tx, *role, string(wanted.Permission), wanted.Reach.String())
		if err != nil {
			return nil, err
		}
		report.Granted += granted
	}
	for index := range plugin.Entities {
		if reach := entityReach(&plugin.Entities[index]); reach != nil {
			granted, err := store.GrantEntityToSystemRoles(ctx, tx, plugin.RecordType(plugin.Entities[index].Key), reach.String())
			if err != nil {
				return nil, err
			}
			report.Granted += granted
		}
	}
	return report, nil
}

func GrantStatuses(ctx context.Context, q database.Querier, plugin *manifest.Manifest) ([]GrantStatus, error) {
	statuses := []GrantStatus{}
	planned := plugin.Grants()
	for start := 0; start < len(planned); {
		end := start
		for end < len(planned) && planned[end].Role == planned[start].Role {
			end++
		}
		status, err := grantStatus(ctx, q, plugin, planned[start:end])
		if err != nil {
			return nil, err
		}
		statuses = append(statuses, *status)
		start = end
	}
	return statuses, nil
}

func grantStatus(ctx context.Context, q database.Querier, plugin *manifest.Manifest, planned []manifest.Grant) (*GrantStatus, error) {
	status := &GrantStatus{Role: planned[0].Role, Expected: len(planned), Missing: []string{}}
	if chosen := preset(plugin, status.Role); chosen != nil {
		status.Label, status.Preset = &chosen.Label, true
	}
	role, err := store.RoleID(ctx, q, status.Role)
	if err != nil {
		return nil, err
	}
	var stored []string
	if status.RoleExists = role != nil; status.RoleExists {
		if stored, err = store.RolePermissions(ctx, q, *role); err != nil {
			return nil, err
		}
	}
	for _, wanted := range planned {
		if !slices.Contains(stored, string(wanted.Permission)) {
			status.Missing = append(status.Missing, string(wanted.Permission))
		}
	}
	status.Granted = status.Expected - len(status.Missing)
	return status, nil
}
