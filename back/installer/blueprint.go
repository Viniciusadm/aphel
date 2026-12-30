package installer

import (
	"cmp"
	"embed"
	"fmt"
	"io/fs"
	"math"
	"path"
	"slices"
	"sync"

	"github.com/pelletier/go-toml/v2"

	"aphel/module"
)

type Section struct {
	Key   string   `toml:"key" json:"key"`
	Label any      `toml:"label" json:"label"`
	Items []string `toml:"items" json:"items"`
}

type Navigation struct {
	Home     *string   `toml:"home"`
	Sections []Section `toml:"sections"`
}

type Role struct {
	Key         string   `toml:"key"`
	Label       string   `toml:"label"`
	Permissions []string `toml:"permissions"`
}

type Blueprint struct {
	Key         string  `toml:"key"`
	Name        any     `toml:"name"`
	Description any     `toml:"description"`
	Position    *int    `toml:"position"`
	Listed      *bool   `toml:"listed"`
	Extends     *string `toml:"extends"`
	Plugins     struct {
		Required    []string `toml:"required"`
		Recommended []string `toml:"recommended"`
		Exclude     []string `toml:"exclude"`
	} `toml:"plugins"`
	Navigation    Navigation `toml:"navigation"`
	Roles         []Role     `toml:"roles"`
	Configuration struct {
		Packages []string `toml:"packages"`
	} `toml:"configuration"`
}

//go:embed blueprints
var blueprintFiles embed.FS

var blueprints = sync.OnceValue(func() map[string]*Blueprint {
	known, err := readBlueprints(blueprintFiles)
	if err != nil {
		panic(err)
	}
	return known
})

func readBlueprints(files fs.FS) (map[string]*Blueprint, error) {
	paths, err := fs.Glob(files, "blueprints/*/blueprint.toml")
	if err != nil {
		return nil, err
	}
	known := map[string]*Blueprint{}
	for _, name := range paths {
		content, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		read := &Blueprint{}
		if err := toml.Unmarshal(content, read); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if read.Key == "" || known[read.Key] != nil {
			return nil, fmt.Errorf("%s: missing or duplicate blueprint key %q", path.Dir(name), read.Key)
		}
		known[read.Key] = read
	}
	for key := range known {
		if _, err := resolve(known, key); err != nil {
			return nil, err
		}
	}
	return known, nil
}

func lineage(known map[string]*Blueprint, key string) ([]*Blueprint, error) {
	var chain []*Blueprint
	for current := &key; current != nil; {
		found := known[*current]
		if found == nil {
			return nil, fmt.Errorf("unknown blueprint: %s", *current)
		}
		if slices.Contains(chain, found) {
			return nil, fmt.Errorf("blueprint %s extends itself", key)
		}
		chain = append(chain, found)
		current = found.Extends
	}
	slices.Reverse(chain)
	return chain, nil
}

func resolve(known map[string]*Blueprint, key string) (*Blueprint, error) {
	chain, err := lineage(known, key)
	if err != nil {
		return nil, err
	}
	resolved := *chain[len(chain)-1]
	resolved.Plugins.Required, resolved.Plugins.Recommended = nil, nil
	resolved.Navigation, resolved.Roles, resolved.Configuration.Packages = Navigation{}, nil, nil
	for _, one := range chain {
		resolved.inherit(one)
	}
	resolved.Plugins.Recommended = slices.DeleteFunc(resolved.Plugins.Recommended, func(key string) bool {
		return slices.Contains(resolved.Plugins.Required, key)
	})
	return &resolved, nil
}

func (b *Blueprint) inherit(one *Blueprint) {
	excluded := func(key string) bool { return slices.Contains(one.Plugins.Exclude, key) }
	b.Plugins.Required = joined(slices.DeleteFunc(b.Plugins.Required, excluded), one.Plugins.Required)
	b.Plugins.Recommended = joined(slices.DeleteFunc(b.Plugins.Recommended, excluded), one.Plugins.Recommended)
	b.Configuration.Packages = joined(b.Configuration.Packages, one.Configuration.Packages)
	b.Navigation.Home = cmp.Or(one.Navigation.Home, b.Navigation.Home)
	for _, section := range one.Navigation.Sections {
		at := slices.IndexFunc(b.Navigation.Sections, func(known Section) bool { return known.Key == section.Key })
		if at < 0 {
			at = len(b.Navigation.Sections)
			b.Navigation.Sections = append(b.Navigation.Sections, Section{Key: section.Key})
		}
		known := &b.Navigation.Sections[at]
		known.Label, known.Items = section.Label, joined(known.Items, section.Items)
	}
	for _, role := range one.Roles {
		at := slices.IndexFunc(b.Roles, func(known Role) bool { return known.Key == role.Key })
		if at < 0 {
			at = len(b.Roles)
			b.Roles = append(b.Roles, Role{Key: role.Key})
		}
		known := &b.Roles[at]
		known.Label, known.Permissions = role.Label, joined(known.Permissions, role.Permissions)
	}
}

func joined(known, added []string) []string {
	found := append([]string{}, known...)
	for _, one := range added {
		if !slices.Contains(found, one) {
			found = append(found, one)
		}
	}
	return found
}

func (b *Blueprint) modules() []string {
	return slices.Concat(b.Plugins.Required, b.Plugins.Recommended)
}

func (b *Blueprint) name() string {
	switch name := b.Name.(type) {
	case string:
		return name
	case map[string]any:
		text, _ := name["en"].(string)
		return text
	}
	return ""
}

func blueprint(key string) *Blueprint {
	found, err := resolve(blueprints(), key)
	if err != nil {
		return nil
	}
	return found
}

func available(app *module.App) []*Blueprint {
	var found []*Blueprint
	for key := range blueprints() {
		one := blueprint(key)
		compiled := !slices.ContainsFunc(one.modules(), func(key string) bool { _, known := app.Module(key); return !known })
		if compiled {
			found = append(found, one)
		}
	}
	slices.SortFunc(found, func(left, right *Blueprint) int {
		return cmp.Or(cmp.Compare(left.position(), right.position()), cmp.Compare(left.Key, right.Key))
	})
	return found
}

func (b *Blueprint) position() int {
	if b.Position == nil {
		return math.MaxInt32
	}
	return *b.Position
}
