package version

import "testing"

func TestRequirements(t *testing.T) {
	for _, known := range []struct {
		requirement, version, written string
		accepted                      bool
	}{
		{"0.1.0", "0.1.1", "^0.1.0", true},
		{"0.1.2", "0.1.1", "^0.1.2", false},
		{">=0.1.0", "0.2.0", ">=0.1.0", true},
		{">=0.1, <0.2", "0.1.9", ">=0.1, <0.2", true},
		{">=0.1, <0.2", "0.2.0", ">=0.1, <0.2", false},
		{"^1.2", "1.9.0", "^1.2", true},
		{"^1.2", "2.0.0", "^1.2", false},
		{"^0.0.3", "0.0.4", "^0.0.3", false},
		{"^0.0", "0.0.9", "^0.0", true},
		{"^0", "0.9.0", "^0", true},
		{"~1.2.3", "1.2.9", "~1.2.3", true},
		{"~1.2.3", "1.3.0", "~1.2.3", false},
		{"~1", "1.3.0", "~1", true},
		{"1.*", "1.3.0", "1.*", true},
		{">1.2", "1.2.9", ">1.2", false},
		{"<=1.2", "1.2.9", "<=1.2", true},
		{"=1.2.3", "1.2.3", "=1.2.3", true},
		{"*", "3.0.0", "*", true},
		{"*", "3.0.0-rc.1", "*", false},
		{">=3.0.0-beta", "3.0.0-rc.1", ">=3.0.0-beta", true},
	} {
		requirement, ok := ParseRequirement(known.requirement)
		if !ok || requirement.String() != known.written || requirement.Accepts(known.version) != known.accepted {
			t.Errorf("%s with %s: %t, %s, %t", known.requirement, known.version, ok, requirement, requirement.Accepts(known.version))
		}
	}
	for _, refused := range []string{"", "a", "1.2.3.4", "01.2", "1.*.2", ">=0.1,"} {
		if _, ok := ParseRequirement(refused); ok {
			t.Errorf("%q must be refused", refused)
		}
	}
}

func TestVersions(t *testing.T) {
	ordered := []string{"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta.2", "1.0.0-beta.11", "1.0.0", "1.0.10"}
	for index := range ordered[1:] {
		before, _ := Parse(ordered[index])
		after, _ := Parse(ordered[index+1])
		if before.Compare(after) >= 0 || after.Compare(before) <= 0 {
			t.Errorf("%s must come before %s", ordered[index], ordered[index+1])
		}
	}
	for _, refused := range []string{"1.0", "v1.0.0", "1.0.01", "1.0.0-01", "1.0.0-", "1.0.0+a..b"} {
		if Valid(refused) {
			t.Errorf("%s must be refused", refused)
		}
	}
}
