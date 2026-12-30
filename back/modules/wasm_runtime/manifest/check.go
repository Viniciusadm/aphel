package manifest

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"aphel/access"
	"aphel/fault"
	"aphel/version"
)

type Host struct {
	Modules         []string
	Hooks           []string
	Operations      []string
	Points          []OwnedPoint
	Extensible      []string
	KnownPermission func(access.Permission) bool
	Holds           func(*Manifest) []string
	OperationOwner  func(key string) string
	OfOtherPlugins  func(key string) bool
}

type OwnedPoint struct {
	Owner   string
	Key     string
	Data    Schema
	Backend bool
}

var (
	methods           = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}
	forwardable       = []string{"authorization"}
	Channels          = []string{"in_app", "email", "push"}
	inputKinds        = []string{"text", "number", "boolean", "select"}
	widgetSizes       = []string{"small", "medium", "large"}
	optionalOperation = regexp.MustCompile(`^[a-z0-9_.]*\.[a-z0-9_.]*$`)
)

type inspection struct {
	*Manifest
	host     *Host
	problems fault.Problems
}

func (i *inspection) check(path, problem string) { i.problems.Check(path, problem) }

func (i *inspection) refuse(refused bool, path, problem string) {
	if refused {
		i.problems.Check(path, problem)
	}
}

func atMost(count, most int, what string) string {
	if count <= most {
		return ""
	}
	return fmt.Sprintf("can list at most %d %s", most, what)
}

func sized(text string, longest int) string {
	if strings.TrimSpace(text) != "" && len(text) <= longest {
		return ""
	}
	return fmt.Sprintf("must have between 1 and %d characters", longest)
}

func oneOf(text string, allowed []string) string {
	if slices.Contains(allowed, text) {
		return ""
	}
	return "must be one of " + strings.Join(allowed, ", ")
}

var keyShape = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func isKey(text string, longest int) bool { return len(text) <= longest && keyShape.MatchString(text) }

func repeated[T any](items []T, index int, key func(*T) string) bool {
	return slices.ContainsFunc(items[:index], func(previous T) bool { return key(&previous) == key(&items[index]) })
}

func uniqueKey[T any](items []T, index, longest int, key func(*T) string) string {
	if isKey(key(&items[index]), longest) && !repeated(items, index, key) {
		return ""
	}
	return "must be a unique lowercase key"
}

func find[T any](items []T, matches func(*T) bool) *T {
	for index := range items {
		if matches(&items[index]) {
			return &items[index]
		}
	}
	return nil
}

func validPermissions(keys []string) bool {
	return !slices.ContainsFunc(keys, func(key string) bool { return !access.Permission(key).Valid() })
}

func (m *Manifest) Check(host *Host) error {
	i := &inspection{Manifest: m, host: host}
	for _, step := range []func(){
		i.identity, i.entities, i.extensions, i.managedRecords, i.declaredHooks, i.points, i.contributions, i.subscriptions, i.routes, i.required,
		i.permissions, i.rolePresets, i.network, i.actions, i.emitted, i.aliases, i.provided, i.offered, i.operations, i.emits,
		i.notifications, i.widgets, i.schedules, i.settings, i.menu,
	} {
		step()
	}
	if i.UI != nil {
		i.UI.check(&i.problems)
		i.refuse(m.Key == DefaultUI || m.Key == "core", "key", "is reserved for interface plugins")
	}
	if len(i.problems) == 0 {
		return nil
	}
	return &fault.Error{Kind: fault.Validation, Code: CodeInvalid, Message: "plugin.toml is invalid", Fields: i.problems}
}

func (i *inspection) identity() {
	i.refuse(i.Key == "custom" || !isKey(i.Key, longestKey), "key",
		fmt.Sprintf("must have up to %d lowercase letters, digits or underscores and start with a letter", longestKey))
	i.refuse(slices.Contains(i.host.Modules, i.Key), "key", "is already used by a built-in module")
	i.check("name", sized(i.Name, longestLabel))
	i.refuse(!version.Valid(i.Version), "version", "must be a semantic version")
	i.refuse(i.API != API, "api", fmt.Sprintf("this Aphel supports plugin API %d", API))
	if i.RequiresAphel == nil {
		return
	}
	requirement, ok := version.ParseRequirement(*i.RequiresAphel)
	switch {
	case !ok:
		i.check("requires_aphel", "must be a version requirement")
	case !requirement.Accepts(version.Current):
		i.check("requires_aphel", fmt.Sprintf("requires Aphel %s, this is %s", requirement, version.Current))
	}
}

func (i *inspection) dottedOwn(key string) bool {
	if !i.OwnsKey(key) {
		return false
	}
	for segment := range strings.SplitSeq(key, ".") {
		if !isKey(segment, longestKey) {
			return false
		}
	}
	return true
}

const ownKeyShape = "must be a unique dotted key starting with `<plugin key>.` or `<provided contract>.`"
