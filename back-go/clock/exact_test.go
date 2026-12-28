package clock

import (
	"testing"
	"time"
)

func TestExactShowsOnlyThePrecisionItHas(t *testing.T) {
	base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	for added, expected := range map[time.Duration]string{
		0:                     "2026-03-01T10:00:00Z",
		5 * time.Millisecond:  "2026-03-01T10:00:00.005Z",
		12 * time.Microsecond: "2026-03-01T10:00:00.000012Z",
	} {
		if written := ExactText(base.Add(added)); written != expected {
			t.Error(written, expected)
		}
	}
}

func TestQuotedTextIsNotAnID(t *testing.T) {
	id := "0190a1b2-0000-7000-8000-000000000001"
	if _, ok := ParseID(`"` + id + `"`); ok {
		t.Error("quoted")
	}
	if found, ok := ParseID(" {" + id + "} "); !ok || found != id {
		t.Error("braces are accepted")
	}
}
