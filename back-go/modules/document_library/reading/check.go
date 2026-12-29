package reading

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/clock"
	"aphel/fault"
	"aphel/payload"
)

const (
	mostRules       = 30
	mostPatterns    = 10
	longestPattern  = 500
	mostOwnerRules  = 20
	longestKey      = 64
	longestName     = 150
	longestGroup    = 100
	longestFileName = 200
	mostRoles       = 20
	mostDays        = 3650
	mostWarnDays    = 365
)

var (
	validities  = []string{None, FixedDays, FromDocument}
	versionings = []string{Replace, Sequence, Period}
)

type OwnerRule struct {
	_          payload.Strict
	Pattern    string `json:"pattern"`
	RecordType string `json:"record_type"`
	Field      string `json:"field"`
}

func Given(written *string) *string {
	if written == nil {
		return nil
	}
	if trimmed := strings.TrimSpace(*written); trimmed != "" {
		return &trimmed
	}
	return nil
}

func longer(written string, most int) bool { return utf8.RuneCountInString(written) > most }

func unwritten(written string, most int) bool {
	return strings.TrimSpace(written) == "" || longer(written, most)
}

func trimmed(written *string) string {
	if written == nil {
		return ""
	}
	return strings.TrimSpace(*written)
}

func (w *Written) Kind(id string) *Kind {
	made := &Kind{
		ID: id, Key: strings.TrimSpace(w.Key), Name: strings.TrimSpace(w.Name), Group: strings.TrimSpace(w.Group), RecordTypes: append([]string{}, w.RecordTypes...),
		NamePattern: strings.TrimSpace(w.NamePattern), Validity: w.Validity, ValidityDays: w.ValidityDays, Versioning: w.Versioning, ByRoot: w.ByRoot,
		Rules: append([]Rule{}, w.Rules...), Position: w.Position, Active: w.Active, Expected: w.Expected, WarnDays: w.WarnDays,
		PortalRoles: append([]string{}, w.PortalRoles...), Assignee: Given(w.Assignee), Service: Given(w.Service), Tracking: Given(w.Tracking),
		UpdatedAt: clock.Moment{Time: clock.Now()},
	}
	if w.Extraction != nil {
		made.Extraction = *w.Extraction
	}
	return made
}

func (k *Kind) Written() Written {
	written := Written{
		Key: k.Key, Name: k.Name, Group: k.Group, RecordTypes: k.RecordTypes, NamePattern: k.NamePattern, Validity: k.Validity, ValidityDays: k.ValidityDays,
		Versioning: k.Versioning, ByRoot: k.ByRoot, Rules: k.Rules, Position: k.Position, Active: k.Active, Expected: k.Expected, WarnDays: k.WarnDays,
		PortalRoles: k.PortalRoles, Assignee: k.Assignee, Service: k.Service, Tracking: k.Tracking,
	}
	if found := k.Extraction; !found.Empty() {
		written.Extraction = &found
	}
	return written
}

func (e *Extraction) Empty() bool {
	return e == nil || len(e.Issued)+len(e.Expires)+len(e.Period)+len(e.Year)+len(e.Identifier) == 0
}

func (w *Written) Check(known func(kind string) bool) fault.Problems {
	var problems fault.Problems
	check := func(valid bool, field, problem string) {
		if !valid {
			problems = append(problems, fault.Violation{Field: field, Message: problem})
		}
	}
	check(w.WarnDays <= mostWarnDays, "warn_days", "warn at most 365 days before")
	unnamed := slices.ContainsFunc(w.PortalRoles, func(role string) bool { return role == "" || len(role) > longestKey })
	check(len(w.PortalRoles) <= mostRoles && !unnamed, "portal_roles", "choose up to 20 roles of the customer area")
	check(len(trimmed(w.Assignee)) <= longestKey, "request_assignee_field", "choose a user field of the record")
	check(len(trimmed(w.Tracking)) <= longestKey, "tracking_field", "choose a multiple choice field of the record")
	check(!longer(trimmed(w.Service), longestName), "request_service", "write a service name with up to 150 characters")
	check(validKey(strings.TrimSpace(w.Key)), "key", "use up to 64 lowercase letters, digits or _")
	check(!unwritten(w.Name, longestName), "name", "write a name with up to 150 characters")
	check(!unwritten(w.Group, longestGroup), "group_name", "write a group with up to 100 characters")
	check(len(w.RecordTypes) > 0, "record_types", "choose at least one kind of record")
	for index, kind := range w.RecordTypes {
		check(known(kind), fmt.Sprintf("record_types.%d", index), "unknown kind of record")
	}
	check(!unwritten(w.NamePattern, longestFileName), "name_pattern", "write a file name pattern with up to 200 characters")
	check(slices.Contains(validities, w.Validity), "validity", "choose none, fixed_days or from_document")
	check(w.Validity != FixedDays || w.ValidityDays != nil && *w.ValidityDays > 0, "validity_days", "enter how many days the document is valid")
	check(w.ValidityDays == nil || *w.ValidityDays <= mostDays, "validity_days", "use at most 3650 days")
	check(slices.Contains(versionings, w.Versioning), "versioning", "choose replace, sequence or period")
	check(len(w.Rules) <= mostRules, "rules", fmt.Sprintf("use at most %d rules", mostRules))
	for index, rule := range w.Rules {
		check(!unwritten(rule.Text, longestPattern), fmt.Sprintf("rules.%d.text", index), fmt.Sprintf("write the text to look for, up to %d characters", longestPattern))
		check(rule.Scope != Line || rule.Line != nil && *rule.Line > 0, fmt.Sprintf("rules.%d.line", index), "enter the line number, starting at 1")
	}
	if w.Extraction != nil {
		w.Extraction.check(check)
	}
	return problems
}

func validKey(key string) bool {
	return key != "" && len(key) <= longestKey && strings.Trim(key, "abcdefghijklmnopqrstuvwxyz0123456789_") == ""
}

func (e *Extraction) check(check func(valid bool, field, problem string)) {
	for _, group := range []struct {
		name     string
		patterns []string
	}{{"issued", e.Issued}, {"expires", e.Expires}, {"period", e.Period}, {"year", e.Year}, {"identifier", e.Identifier}} {
		name := "extraction." + group.name
		check(len(group.patterns) <= mostPatterns, name, fmt.Sprintf("use at most %d patterns", mostPatterns))
		for index, pattern := range group.patterns {
			at := fmt.Sprintf("%s.%d", name, index)
			if unwritten(pattern, longestPattern) {
				check(false, at, fmt.Sprintf("write a pattern with up to %d characters", longestPattern))
			} else if _, err := Compile(pattern); err != nil {
				check(false, at, "invalid pattern: "+err.Error())
			}
		}
	}
}

func CheckOwnerRules(rules []OwnerRule, known func(kind string) bool) fault.Problems {
	var problems fault.Problems
	add := func(field, problem string) {
		problems = append(problems, fault.Violation{Field: field, Message: problem})
	}
	if len(rules) > mostOwnerRules {
		add("rules", fmt.Sprintf("use at most %d rules", mostOwnerRules))
	}
	for index, rule := range rules {
		at := fmt.Sprintf("rules.%d.", index)
		compiled, err := Compile(rule.Pattern)
		if err != nil {
			add(at+"pattern", "invalid pattern: "+err.Error())
		} else if compiled.NumSubexp() == 0 {
			add(at+"pattern", `the pattern needs a group, such as (?<value>\d+), with the part of the path to look up`)
		}
		if !known(rule.RecordType) {
			add(at+"record_type", "unknown kind of record")
		}
		if strings.TrimSpace(rule.Field) == "" || len(rule.Field) > longestKey {
			add(at+"field", "choose the field to look up")
		}
	}
	return problems
}

func TidyOwnerRules(rules []OwnerRule) []OwnerRule {
	tidy := append([]OwnerRule{}, rules...)
	for index := range tidy {
		tidy[index].Field = strings.TrimSpace(tidy[index].Field)
	}
	return tidy
}

func (r *OwnerRule) Value(path string) string {
	compiled, err := Compile(r.Pattern)
	if err != nil {
		return ""
	}
	found := compiled.FindStringSubmatch(path)
	if found == nil {
		return ""
	}
	group := compiled.SubexpIndex("value")
	if group < 0 || found[group] == "" {
		group = 1
	}
	if group >= len(found) {
		return ""
	}
	return strings.TrimSpace(found[group])
}
