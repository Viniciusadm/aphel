package configuration

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"aphel/module"

	"golang.org/x/mod/semver"
)

const (
	longestPackageID = 128
	longestVersion   = 64
)

type FragmentCollection struct {
	Path   string
	Kind   string
	Fields []string
}

type FragmentLayout struct {
	Section     string
	Collections []FragmentCollection
	Nested      *NestedFragments
}

type NestedFragments struct {
	Parent   string
	Child    string
	Children string
}

func LayoutOf(ctx context.Context, section string) (*FragmentLayout, error) {
	declared, err := module.Extensions[*FragmentLayout](ctx)
	if err != nil {
		return nil, err
	}
	for _, layout := range declared {
		if layout.Section == section {
			return layout, nil
		}
	}
	return nil, nil
}

type Identity struct {
	ID          string  `json:"id"`
	Version     string  `json:"version"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Author      *string `json:"author"`
	Locale      string  `json:"locale"`
	MinAphel    string  `json:"min_aphel_version"`
}

func (p *Package) Identity() *Identity {
	if p.ID == nil || p.Version == nil {
		return nil
	}
	return &Identity{*p.ID, *p.Version, p.Name, p.Description, p.Author, p.Locale, p.MinAphel}
}

var packageID = regexp.MustCompile(`^[a-z0-9]+([.\-_][a-z0-9]+)*$`)

var release = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)([-+].+)?$`)

func ValidVersion(written string) bool {
	tidy := strings.TrimSpace(written)
	return len(written) <= longestVersion && release.MatchString(tidy) && semver.IsValid("v"+tidy)
}

func CompareVersions(left, right string) int {
	return semver.Compare("v"+strings.TrimSpace(left), "v"+strings.TrimSpace(right))
}

func (p *Package) IdentityIssues() []Issue {
	var issues []Issue
	switch {
	case p.ID == nil:
		issues = append(issues, Issue{"id", "package_not_versioned", "a versioned package needs a stable id such as aphel.b2b"})
	case len(*p.ID) > longestPackageID || !packageID.MatchString(*p.ID):
		issues = append(issues, Issue{"id", "invalid_package_id",
			fmt.Sprintf("must have up to %d lowercase letters or digits, separated by single dots, dashes or underscores", longestPackageID)})
	}
	switch {
	case p.Version == nil:
		issues = append(issues, Issue{"version", "package_not_versioned", "a versioned package needs a semantic version such as 1.0.0"})
	case !ValidVersion(*p.Version):
		issues = append(issues, Issue{"version", "invalid_version", "must be a semantic version such as 1.2.0"})
	}
	return issues
}

type InstalledVersion struct {
	ID              string
	PackageID       string
	Version         string
	Name            string
	InstallID       string
	Origin          *string
	Hash            string
	Package         json.RawMessage
	InstalledBy     *string
	InstalledByName *string
	InstalledAt     time.Time
}

type Resolution string

const (
	KeepLocal     Resolution = "keep_local"
	AcceptPackage Resolution = "accept_package"
)

func (Resolution) Choices() []string { return []string{"keep_local", "accept_package"} }

type VersionItem struct {
	ID              string   `json:"id"`
	Section         string   `json:"section"`
	Kind            string   `json:"kind"`
	Key             string   `json:"key"`
	Label           string   `json:"label"`
	PackageStatus   string   `json:"package_status"`
	PackageChanges  []Change `json:"package_changes"`
	LocallyModified bool     `json:"locally_modified"`
	Conflict        bool     `json:"conflict"`
	Plan            *Item    `json:"plan"`
}

func (i *VersionItem) NeedsResolution() bool {
	return i.Conflict || i.Plan != nil && i.Plan.Resolvable()
}

type VersionSummary struct {
	Added           int `json:"added"`
	Changed         int `json:"changed"`
	Removed         int `json:"removed"`
	Unchanged       int `json:"unchanged"`
	LocallyModified int `json:"locally_modified"`
	Conflicts       int `json:"conflicts"`
}

type Comparison struct {
	Package     *Identity
	Installed   *InstalledVersion
	Relation    *string
	Valid       bool
	Issues      []Issue
	Sections    []string
	Items       []VersionItem
	Summary     VersionSummary
	Fingerprint string
}

type ApplyVersion struct {
	Package     json.RawMessage
	Origin      *string
	Checksum    *string
	Resolutions map[string]Resolution
	Fingerprint string
}

type VersionResult struct {
	Version         *InstalledVersion
	PreviousVersion *string
	KeptLocal       []string
	Summary         Summary
}

type Versions interface {
	Compare(ctx context.Context, content json.RawMessage) (*Comparison, error)
	Apply(ctx context.Context, request ApplyVersion) (*VersionResult, error)
}

func VersionsOf(ctx context.Context) (Versions, error) {
	return module.Require[Versions](ctx, "configuration_versions_unavailable", "configuration versioning is not enabled")
}
