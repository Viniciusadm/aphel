package records

import "maps"

func (o *operation) Mark() func() {
	before := operation{o.id, maps.Clone(o.states), maps.Clone(o.removed)}
	return func() { *o = before }
}
