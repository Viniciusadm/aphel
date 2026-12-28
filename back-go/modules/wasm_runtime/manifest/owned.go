package manifest

import (
	"cmp"
	"net/url"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/field"
	"aphel/payload"
	"aphel/schema"
)

var EntityActions = []string{"read", "create", "update", "delete", "archive", "export"}

func (m *Manifest) NeedsBackend() bool {
	return len(m.Hooks.Subscribe) > 0 || len(m.Events) > 0 || len(m.Routes) > 0 || len(m.Schedules) > 0 || len(m.Actions) > 0 || len(m.Widgets) > 0 ||
		m.Privacy.SubjectData
}

func (m *Manifest) RecordType(entity string) string { return m.Key + "." + entity }

func (m *Manifest) ObjectKey(entity string) string { return m.Key + "_" + entity }

func (m *Manifest) RecordTypes() []string {
	types := make([]string, len(m.Entities))
	for index := range m.Entities {
		types[index] = m.RecordType(m.Entities[index].Key)
	}
	return types
}

func (m *Manifest) ExtensibleTypes() []string {
	var types []string
	for index := range m.Entities {
		if m.Entities[index].Extensible {
			types = append(types, m.RecordType(m.Entities[index].Key))
		}
	}
	return types
}

func (m *Manifest) Entity(recordType string) *Entity {
	return find(m.Entities, func(known *Entity) bool { return m.RecordType(known.Key) == recordType })
}

func (e *Entity) Declaration() (*schema.Declaration, error) {
	written, err := payload.Encode(e)
	if err != nil {
		return nil, err
	}
	return schema.Read(written)
}

func (m *Manifest) Targets() []string {
	var targets []string
	add := func(known *Field) {
		if known.Type == string(field.Record) && known.Target != nil {
			targets = append(targets, *known.Target)
		}
	}
	for index := range m.Entities {
		for at := range m.Entities[index].Fields {
			add(&m.Entities[index].Fields[at])
		}
		for _, reference := range m.Entities[index].References {
			if reference.Target != "" {
				targets = append(targets, reference.Target)
			}
		}
	}
	for index := range m.Fields {
		add(&m.Fields[index].Field)
	}
	return targets
}

func (m *Manifest) OwnsKey(key string) bool {
	if strings.HasPrefix(key, m.Key+".") {
		return true
	}
	return slices.ContainsFunc(m.Provides.Contracts, func(contract string) bool {
		name, _, _ := strings.Cut(contract, "@")
		return strings.HasPrefix(key, name+".")
	})
}

func (m *Manifest) DeclaredPoint(key string) *Point {
	return find(m.Points, func(known *Point) bool { return known.Key == key })
}

func (m *Manifest) DeclaredHook(key string) *DeclaredHook {
	return find(m.Hooks.Declare, func(known *DeclaredHook) bool { return known.Key == key })
}

func (m *Manifest) ProvidedOperation(key string) *ProvidedOperation {
	return find(m.Provides.Operations, func(known *ProvidedOperation) bool { return known.Key == key })
}

func (m *Manifest) OwnPoints() []OwnedPoint {
	points := make([]OwnedPoint, len(m.Points))
	for index, point := range m.Points {
		points[index] = OwnedPoint{Owner: m.Key, Key: point.Key, Data: point.Data, Backend: point.Backend}
	}
	return points
}

func (m *Manifest) ContributesToBackend(points []OwnedPoint) bool {
	return slices.ContainsFunc(m.Contribute, func(contribution Contribution) bool {
		return slices.ContainsFunc(points, func(point OwnedPoint) bool { return point.Backend && point.Key == contribution.Point })
	})
}

func (c *Contribution) Limit() time.Duration {
	seconds := uint64(usualTimeout)
	if c.Timeout != nil {
		seconds = *c.Timeout
	}
	return time.Duration(min(max(seconds, 1), LongestTimeout)) * time.Second
}

func (u *Uses) Unmet(provided []string) []string {
	return slices.DeleteFunc(slices.Clone(u.Required), func(contract string) bool { return slices.Contains(provided, contract) })
}

func (m *Manifest) CreatesByUniqueKey(recordType string, values map[string]any) bool {
	entity := m.Entity(recordType)
	if entity == nil {
		return false
	}
	missing := func(key string) bool {
		value := values[key]
		text, textual := value.(string)
		return value == nil || textual && strings.TrimSpace(text) == ""
	}
	return slices.ContainsFunc(entity.Fields, func(known Field) bool { return known.Unique && !missing(known.Key) }) ||
		slices.ContainsFunc(entity.Indexes, func(index Index) bool {
			return index.Unique && len(index.Fields) > 0 && !slices.ContainsFunc(index.Fields, missing)
		})
}

func (m *Manifest) declares(permission string) bool {
	return slices.ContainsFunc(m.Permissions, func(declared Permission) bool { return declared.Key == permission })
}

func (m *Manifest) Allows(permission access.Permission) bool {
	key := string(permission)
	return slices.Contains(m.Requires, key) || slices.Contains(m.OptionalRequires, key) || m.declares(key) ||
		slices.ContainsFunc(m.RecordTypes(), func(owned string) bool { return strings.HasPrefix(key, owned+".") })
}

func (m *Manifest) EntityPermissions() []string {
	var permissions []string
	for _, owned := range m.RecordTypes() {
		for _, action := range EntityActions {
			permissions = append(permissions, owned+"."+action)
		}
	}
	return permissions
}

type Grant struct {
	Role       string
	Permission access.Permission
	Reach      access.Reach
}

func (m *Manifest) Grants() []Grant {
	var grants []Grant
	for _, declared := range m.Permissions {
		for _, role := range declared.GrantTo {
			grants = append(grants, Grant{role, access.Permission(declared.Key), access.Organization})
		}
	}
	for _, preset := range m.RolePresets {
		reach, known := access.ParseReach(preset.Scope)
		if !known {
			reach = access.Organization
		}
		for _, permission := range preset.Permissions {
			grants = append(grants, Grant{preset.Key, access.Permission(permission), reach})
		}
	}
	slices.SortFunc(grants, func(left, right Grant) int {
		return cmp.Or(cmp.Compare(left.Role, right.Role), cmp.Compare(left.Permission, right.Permission), cmp.Compare(left.Reach, right.Reach))
	})
	return slices.CompactFunc(grants, func(left, right Grant) bool { return left.Role == right.Role && left.Permission == right.Permission })
}

func canonicalHost(host string) string { return strings.ToLower(strings.TrimRight(host, ".")) }

func (m *Manifest) HostAllowed(host string) bool {
	host = canonicalHost(host)
	return slices.ContainsFunc(m.HTTP.AllowedHosts, func(pattern string) bool {
		if domain, wild := strings.CutPrefix(pattern, "*."); wild {
			return strings.HasSuffix(host, "."+domain)
		}
		return pattern == host
	})
}

func (m *Manifest) SettingHostAllowed(settings map[string]any, host string) bool {
	host = canonicalHost(host)
	return slices.ContainsFunc(m.HTTP.SettingHosts, func(key string) bool {
		written, _ := settings[key].(string)
		configured, err := url.Parse(strings.TrimSpace(written))
		return err == nil && configured.Scheme != "" && configured.Hostname() != "" && canonicalHost(configured.Hostname()) == host
	})
}

func ValidOrigin(origin string) bool {
	parsed, err := url.Parse(origin)
	return err == nil && strings.EqualFold(parsed.Scheme, "https") && parsed.Hostname() != "" && !strings.Contains(parsed.Host, "*") && parsed.User == nil &&
		(parsed.Path == "" || parsed.Path == "/") && parsed.RawQuery == "" && !parsed.ForceQuery && !strings.Contains(origin, "#")
}

func (m *Manifest) EventType(name string) string { return EventPrefix + m.Key + "." + name }

func (m *Manifest) Subscribes(hook, recordType string) (priority int32, subscribed bool) {
	found := find(m.Hooks.Subscribe, func(known *Subscription) bool {
		return known.Hook == hook && (slices.Contains(known.RecordTypes, recordType) || slices.Contains(known.RecordTypes, Everything))
	})
	if found == nil {
		return 0, false
	}
	return found.Priority, true
}

func (m *Manifest) Consumes(event string) bool {
	return slices.ContainsFunc(m.Events, func(pattern string) bool {
		prefix, wild := strings.CutSuffix(pattern, "*")
		return pattern == event || wild && strings.HasSuffix(prefix, ".") && strings.HasPrefix(event, prefix)
	})
}

func (m *Manifest) UsesOperation(key string) bool {
	return slices.Contains(m.Operations, key) || slices.Contains(m.OptionalOperations, key)
}

func (r *ManagedRecord) LocksEverything() bool { return slices.Contains(r.Fields, Everything) }

func (r *ManagedRecord) Locks(field string) bool {
	return r.LocksEverything() || slices.Contains(r.Fields, field) || r.WhenField != nil && *r.WhenField == field
}

func (m *Menu) HidesOwnEntities() bool { return m.OwnEntities != nil && *m.OwnEntities == "hidden" }

func (m *Menu) Empty() bool { return !m.Flat && !m.HidesOwnEntities() }
