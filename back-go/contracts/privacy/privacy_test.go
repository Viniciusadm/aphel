package privacy

import (
	"slices"
	"testing"

	"aphel/record"
)

func TestTraitsAreReadFromCodeAndFromManifests(t *testing.T) {
	declared := &record.Entity{Traits: Protects("cpf").With(RecentBy("seen_at"))}
	manifest := &record.Entity{Traits: record.Traits{fieldsTrait: map[string]any{"protected_fields": []any{"cpf"}}}}
	for _, entity := range []*record.Entity{declared, manifest} {
		if fields, err := ProtectedFields(entity); err != nil || !slices.Equal(fields, []string{"cpf"}) {
			t.Error(fields, err)
		}
	}
	if fields, err := RecencyFields(declared); err != nil || !slices.Equal(fields, []string{"seen_at"}) {
		t.Error(fields, err)
	}
	if fields, err := RecencyFields(manifest); err != nil || fields != nil {
		t.Error(fields, err)
	}
}
