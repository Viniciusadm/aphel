package fault

import "slices"

type Problems []Violation

func (p *Problems) Check(field, problem string) {
	if problem != "" {
		*p = append(*p, Violation{Field: field, Message: problem})
	}
}

func (p Problems) Failure(message string) error {
	if len(p) == 0 {
		return nil
	}
	return Fields(message, p...)
}

func (p Problems) On(field string) bool {
	return slices.ContainsFunc(p, func(known Violation) bool { return known.Field == field })
}
