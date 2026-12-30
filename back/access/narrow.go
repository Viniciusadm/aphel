package access

import "slices"

const (
	PluginService     = "plugin"
	AutomationService = "automation"
)

func (s *Scope) Narrowed(catalog []Definition, allows func(Permission) bool) *Scope {
	allowed := slices.DeleteFunc(s.Grants(catalog), func(grant Grant) bool { return !allows(grant.Permission) })
	narrowed := *s
	narrowed.everything, narrowed.Extension = false, nil
	narrowed.grants = NewScope(s.UserID, s.RoleKey, allowed).grants
	return &narrowed
}

func (s *Scope) NarrowedFrom(catalog []Definition, allows func(Permission) bool) *Scope {
	narrowed := s.Narrowed(catalog, allows)
	if narrowed.origin == nil {
		narrowed.origin = s
	}
	return narrowed
}

func (s *Scope) Origin() *Scope {
	if s.origin == nil {
		return s
	}
	restored := *s
	restored.grants, restored.everything, restored.Extension, restored.origin = s.origin.grants, s.origin.everything, s.origin.Extension, nil
	return &restored
}

func (s *Scope) Extended(added []Definition) *Scope {
	extended := *s
	extended.Extension = slices.Clone(s.Extension)
	for _, definition := range added {
		if !slices.ContainsFunc(extended.Extension, func(known Definition) bool { return known.Permission == definition.Permission }) {
			extended.Extension = append(extended.Extension, definition)
		}
	}
	return &extended
}

func (s *Scope) ActingAs(kind, id string) *Scope {
	acting := *s
	acting.Service = &Service{Kind: kind, ID: id}
	return &acting
}

func (s *Scope) serving(kind string) string {
	if s.Service == nil || s.Service.Kind != kind {
		return ""
	}
	return s.Service.ID
}

func (s *Scope) Plugin() string { return s.serving(PluginService) }

func (s *Scope) Automation() string { return s.serving(AutomationService) }
