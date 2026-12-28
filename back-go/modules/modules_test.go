package modules

import (
	"testing"

	"aphel/module"
)

func TestReferencesAreDeclaredAsTheyAreRead(t *testing.T) {
	for _, declared := range All() {
		for _, extension := range declared.Extensions {
			if reference, wrong := extension.(module.Reference); wrong {
				t.Errorf("the module %s declares the reference %s by value", declared.Key, reference.Kind)
			}
		}
	}
}
