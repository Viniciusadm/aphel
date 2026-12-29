package modules

import (
	"testing"

	"aphel/contracts/configuration"
	"aphel/contracts/tasks"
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

func TestAnActivityTypeIsReferredToByOneName(t *testing.T) {
	found := 0
	for _, declared := range All() {
		for _, extension := range declared.Extensions {
			switch known := extension.(type) {
			case *module.Reference:
				if known.Kind == tasks.ActivityType {
					found++
				}
			case *configuration.References:
				if known.Kind == tasks.ActivityType {
					found++
				}
			}
		}
	}
	if found != 2 {
		t.Errorf("the activity type is declared as %d references, expected one for steps and one for packages", found)
	}
}

func TestEveryOperationSaysWhatItDoes(t *testing.T) {
	for _, declared := range All() {
		for _, extension := range declared.Extensions {
			if operation, known := extension.(*module.OperationEntry); known && operation.Spec.Effect == "" {
				t.Errorf("the operation %s of the module %s has no effect", operation.Key, declared.Key)
			}
		}
	}
}

func TestEveryPublicEventSaysWhatItCarries(t *testing.T) {
	for _, declared := range All() {
		for _, event := range declared.Public {
			if event.Resource.Payload == (event.Resource.Schema != "") {
				t.Errorf("the public event %s of the module %s needs either a schema or its own payload", event.Type, declared.Key)
			}
		}
	}
}
