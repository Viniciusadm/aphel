package clock

import "testing"

func TestDaysAreReadFromText(t *testing.T) {
	var day Day
	for written, problem := range map[string]string{
		"2026-10-05": "", "2026-2-3": "", "": "premature end of input", "2026-10": "premature end of input", "2026-13-01": "input is out of range",
		"2026-10-05T10:00": "trailing input", "05/10/2026": "input contains invalid characters",
	} {
		err := day.Accept(written)
		if (err == nil) != (problem == "") || err != nil && err.Error() != problem {
			t.Errorf("%q: %v", written, err)
		}
	}
	if day.Accept(7.0) == nil || day.UnmarshalJSON([]byte(`"2026-10-05"`)) != nil || day.String() != "2026-10-05" {
		t.Error(day)
	}
}
