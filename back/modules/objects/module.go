package objects

import (
	"aphel/module"
	"aphel/objects/settings"
)

var Module = module.Module{
	Key:        "objects",
	Name:       "Objects",
	Routes:     settings.Mount,
	Extensions: []any{writer{}, stagedRecords{}, section, sectionFragments},
}
