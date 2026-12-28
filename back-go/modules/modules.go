package modules

import (
	"slices"

	"aphel/module"
	"aphel/modules/pending"
	"aphel/modules/tagging"
)

func All() []module.Module {
	return append(slices.Clone(pending.Modules), tagging.Module)
}
