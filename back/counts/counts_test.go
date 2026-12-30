package counts

import (
	"crypto/sha256"
	"testing"
)

func TestChangesForgetTheCounts(t *testing.T) {
	known := &cache{known: map[[sha256.Size]byte]counted{}}
	total := 3
	count := func() (int, error) { return total, nil }
	ask := func(expected int, moment string) {
		t.Helper()
		if found, err := known.of([sha256.Size]byte{}, count); err != nil || found != expected {
			t.Errorf("%s: %d, %v", moment, found, err)
		}
	}
	ask(3, "first")
	total = 2
	ask(3, "remembered")
	known.changed()
	ask(2, "after a change")
}

func TestACountOlderThanTheChangeIsNotKept(t *testing.T) {
	known := &cache{known: map[[sha256.Size]byte]counted{}}
	if found, err := known.of([sha256.Size]byte{}, func() (int, error) {
		known.changed()
		return 3, nil
	}); err != nil || found != 3 {
		t.Error(found, err)
	}
	if len(known.known) > 0 {
		t.Error("an old count was kept")
	}
}
