package configuration

import (
	"context"
	"encoding/json"
	"time"

	"aphel/database"
	"aphel/fault"
	"aphel/module"
)

const Key = "config_packages"

var Contract = module.Contract{Name: "configuration", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: "configuration.versions", Kind: module.ExtensionPointKey, Description: "Scoped configuration package version comparison and application"},
	{Key: "configuration.references", Kind: module.ExtensionPointKey, Description: "Owner-provided portable reference keys"},
	{Key: "configuration.packages", Kind: module.ExtensionPointKey, Description: "Scoped configuration package execution"},
	{Key: "configuration.catalog", Kind: module.ExtensionPointKey, Description: "Scoped configuration template and installation references"},
	{Key: "configuration.section", Kind: module.ExtensionPointKey, Description: "Owner-provided portable configuration sections"},
	{Key: "configuration.fragments", Kind: module.ExtensionPointKey, Description: "Owner-provided version fragment metadata"},
}}

const (
	RolesSection = "roles"
	TeamsSection = "teams"

	CodeKeysUnavailable = "configuration_keys_unavailable"
)

type Section interface {
	Key() string
	Order() int
	Export(ctx context.Context) (any, error)
	Validate(ctx context.Context, whole *Package, content any) ([]Issue, error)
	Plan(ctx context.Context, whole *Package, content any) ([]Item, error)
	Apply(ctx context.Context, tx *database.Tx, run *Run) error
}

type Pruning interface {
	Prune(ctx context.Context, content any, unavailable UnavailableFields) (kept any, removed []string, err error)
}

type Run struct {
	Package   *Package
	Content   any
	Decisions Decisions
	Applied   *Applied
}

type Applied struct {
	At       time.Time
	resolved map[[2]string]string
}

func NewApplied(at time.Time) *Applied { return &Applied{At: at, resolved: map[[2]string]string{}} }

func (a *Applied) Resolve(kind, key, id string) { a.resolved[[2]string{kind, key}] = id }

func (a *Applied) Resolved(kind, key string) string { return a.resolved[[2]string{kind, key}] }

type Keys interface {
	Keys(ctx context.Context, kind string) (map[string]string, error)
	Assign(ctx context.Context, tx *database.Tx, kind, id, key string) error
}

func KeysOf(ctx context.Context) (Keys, error) {
	return module.Require[Keys](ctx, CodeKeysUnavailable, "configuration key service is not enabled")
}

type References struct {
	Kind        string
	PackageKeys func(whole *Package) []string
	Keys        func(ctx context.Context) (map[string]string, error)
}

func ReferenceKeys(ctx context.Context, kind string) (map[string]string, error) {
	declared, err := module.Extensions[*References](ctx)
	if err != nil {
		return nil, err
	}
	return keysFrom(ctx, kind, declared)
}

func StoredReferenceKeys(ctx context.Context, kind string) (map[string]string, error) {
	declared, err := module.AllExtensions[*References](ctx)
	if err != nil {
		return nil, err
	}
	return keysFrom(ctx, kind, declared)
}

func keysFrom(ctx context.Context, kind string, declared []*References) (map[string]string, error) {
	var source *References
	for _, known := range declared {
		if known.Kind != kind {
			continue
		}
		if source != nil {
			return nil, fault.New(fault.Configuration, "", "multiple configuration reference sources for "+kind)
		}
		source = known
	}
	if source == nil {
		return map[string]string{}, nil
	}
	return source.Keys(ctx)
}

func HasReferences(ctx context.Context, kind string) (bool, error) {
	declared, err := module.Extensions[*References](ctx)
	if err != nil {
		return false, err
	}
	for _, known := range declared {
		if known.Kind == kind {
			return true, nil
		}
	}
	return false, nil
}

func PackageReferenceKeys(ctx context.Context, whole *Package, kind string) (map[string]bool, error) {
	declared, err := module.Extensions[*References](ctx)
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, known := range declared {
		if known.Kind != kind || known.PackageKeys == nil {
			continue
		}
		for _, key := range known.PackageKeys(whole) {
			found[key] = true
		}
	}
	return found, nil
}

type Source struct {
	Package  json.RawMessage
	Template string
}

type ExportRequest struct {
	Sections    *[]string `json:"sections"`
	Name        *string   `json:"name"`
	Description *string   `json:"description"`
	Author      *string   `json:"author"`
	Locale      *string   `json:"locale"`
}

type ApplyRequest struct {
	Source      Source
	Decisions   Decisions
	Fingerprint string
}

type Install struct {
	ID              string
	Name            string
	FormatVersion   int
	TemplateKey     *string
	Package         json.RawMessage
	Summary         map[string]any
	InstalledBy     *string
	InstalledByName *string
	InstalledAt     time.Time
}

type Result struct {
	Install *Install
	Applied []Item
	Summary Summary
}

type Packages interface {
	Export(ctx context.Context, request ExportRequest, locale string) (*Package, error)
	Plan(ctx context.Context, source Source) (*Plan, error)
	Apply(ctx context.Context, request ApplyRequest) (*Result, error)
}

func PackagesOf(ctx context.Context) (Packages, error) {
	return module.Require[Packages](ctx, "configuration_packages_unavailable", "configuration packages is not enabled")
}

type InstallationReference struct {
	ID          string
	TemplateKey *string
}

type Catalog interface {
	InstalledVersions(ctx context.Context) ([][2]string, error)
	TemplateExists(key, locale string) bool
	Installation(ctx context.Context, id string) (*InstallationReference, error)
}

func Assigned(ctx context.Context, kind string, items []Named) ([]Keyed, error) {
	keys, err := KeysOf(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := keys.Keys(ctx, kind)
	if err != nil {
		return nil, err
	}
	return AssignKeys(items, stored), nil
}
