package manifest

import (
	"fmt"
	"slices"
	"strings"

	"aphel/access"
)

const (
	mostOperations = 100
	mostPresets    = 20
)

func (i *inspection) routes() {
	for index := range i.Routes {
		route := &i.Routes[index]
		path := fmt.Sprintf("routes[%d]", index)
		i.check(path+".method", oneOf(route.Method, methods))
		i.refuse(!strings.HasPrefix(route.Path, "/") || strings.Contains(route.Path, ".."), path+".path", "must start with /")
		i.refuse(route.Site && route.Public, path+".site", "a route is either public or a site route")
		if route.Permission != nil {
			open := route.Public || route.Site
			i.refuse(open, path+".permission", "public and site routes cannot require a permission")
			i.refuse(!open && !i.grantable(access.Permission(*route.Permission)), path+".permission", "must be a known permission or one the plugin declares")
		}
		i.refuse(len(route.ForwardHeaders) > 0 && (!route.Public || route.Site), path+".forward_headers", "only public routes can forward sensitive headers")
		for position, header := range route.ForwardHeaders {
			i.check(fmt.Sprintf("%s.forward_headers[%d]", path, position), oneOf(header, forwardable))
		}
	}
}

func (i *inspection) ofCustomRecord(permission access.Permission) bool {
	last := strings.LastIndexByte(string(permission), '.')
	return last > 0 && i.custom(string(permission)[:last])
}

func (i *inspection) grantable(permission access.Permission) bool {
	return permission.Valid() && (i.host.KnownPermission(permission) || i.ofCustomRecord(permission) ||
		slices.Contains(i.EntityPermissions(), string(permission)) || i.declares(string(permission)))
}

func (i *inspection) required() {
	for index, required := range i.Requires {
		permission := access.Permission(required)
		i.refuse(!permission.Valid() || !i.host.KnownPermission(permission) && !i.ofCustomRecord(permission), fmt.Sprintf("requires[%d]", index), "is not a known permission")
	}
	for index, optional := range i.OptionalRequires {
		i.refuse(!access.Permission(optional).Valid(), fmt.Sprintf("optional_requires[%d]", index), "is not a valid permission")
	}
}

func (i *inspection) permissions() {
	for index := range i.Permissions {
		declared := &i.Permissions[index]
		path := fmt.Sprintf("permissions[%d]", index)
		permission := access.Permission(declared.Key)
		i.refuse(!i.OwnsKey(declared.Key) || !permission.Valid() || i.host.KnownPermission(permission), path+".key",
			fmt.Sprintf("must be %s.<action> with lowercase letters and underscores", i.Key))
		i.check(path+".label", sized(declared.Label, longestLabel))
		i.refuse(slices.ContainsFunc(declared.GrantTo, func(role string) bool { return !isKey(role, longestName) }), path+".grant_to", "must list role keys")
		i.refuse(!validPermissions(declared.Follows), path+".follows", "must list permission keys")
		i.refuse(!validPermissions(declared.Needs), path+".needs", "must list permission keys")
	}
}

func (i *inspection) rolePresets() {
	i.check("role_presets", atMost(len(i.RolePresets), mostPresets, "role presets"))
	for index := range i.RolePresets {
		preset := &i.RolePresets[index]
		path := fmt.Sprintf("role_presets[%d]", index)
		i.refuse(!isKey(preset.Key, longestName) || preset.Key == access.AdminRole || repeated(i.RolePresets, index, func(known *RolePreset) string { return known.Key }),
			path+".key", "must be a unique lowercase role key other than admin")
		i.check(path+".label", sized(preset.Label, 140))
		i.refuse(!validScope(preset.Scope), path+".scope", scopeShape)
		i.refuse(preset.Home != nil && (!strings.HasPrefix(*preset.Home, "/") || strings.HasPrefix(*preset.Home, "//") || len(*preset.Home) > 200), path+".home",
			"must be an application path starting with a single slash")
		i.refuse(len(preset.Permissions) == 0, path+".permissions", "must list at least one permission")
		for position, permission := range preset.Permissions {
			i.refuse(!i.presettable(permission), fmt.Sprintf("%s.permissions[%d]", path, position),
				"must be a declared permission, a required permission or a permission of the plugin's entities")
		}
	}
}

func (i *inspection) presettable(permission string) bool {
	return i.declares(permission) || slices.Contains(i.Requires, permission) || slices.Contains(i.OptionalRequires, permission) ||
		slices.Contains(i.EntityPermissions(), permission)
}

func (i *inspection) operations() {
	const offered = "must be a unique operation offered by this Aphel (see GET /api/v1/wasm-runtime/host-catalog)"
	i.check("operations", atMost(len(i.Operations), mostOperations, "operations"))
	for index, operation := range i.Operations {
		own := slices.ContainsFunc(i.Provides.Operations, func(provided ProvidedOperation) bool { return provided.Key == operation })
		i.refuse(!own && !slices.Contains(i.host.Operations, operation) || slices.Contains(i.Operations[:index], operation), fmt.Sprintf("operations[%d]", index), offered)
	}
	i.refuse(len(i.Operations)+len(i.OptionalOperations) > mostOperations, "optional_operations",
		fmt.Sprintf("operations and optional_operations can list at most %d operations together", mostOperations))
	for index, operation := range i.OptionalOperations {
		i.refuse(len(operation) > 128 || !optionalOperation.MatchString(operation) || slices.Contains(i.Operations, operation) || slices.Contains(i.OptionalOperations[:index], operation),
			fmt.Sprintf("optional_operations[%d]", index), "must be a unique operation key not listed in operations")
	}
}

func (i *inspection) aliases() {
	for native, own := range sorted(i.Aliases) {
		i.refuse(!strings.HasPrefix(native, "/") || !strings.HasPrefix(own, "/"), "aliases."+native, "paths must start with /")
	}
	i.refuse(len(i.Aliases) > 0 && len(i.host.Holds(i.Manifest)) == 0, "aliases", "aliases need `provides.contracts` that holds a native module")
}
