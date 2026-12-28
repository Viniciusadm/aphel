package choices

import (
	"testing"

	"aphel/fault"
	"aphel/portable"
)

var colors = &List{Code: "color", Label: "color", Most: 2, Longest: 5}

func TestTheKeyComesFromTheNameAndNeverRepeats(t *testing.T) {
	existing := []Choice{{Key: "no_budget", Position: 4}, {Key: "no_budget_2"}}
	if key, err := colors.freeKey(existing, "", "No budget"); err != nil || key != "no_budget_3" {
		t.Fatal(key, err)
	}
	if _, err := colors.freeKey(existing, "no_budget", ""); !fault.Is(err, "color_key_taken") {
		t.Fatal(err)
	}
	if position := nextPosition(existing); position != 5 {
		t.Fatal(position)
	}
}

func TestTheOrderListsEveryChoiceOnce(t *testing.T) {
	const first, second = "0192f0c4-7d0e-7a8a-9f3e-3c2b1a0d9e01", "0192f0c4-7d0e-7a8a-9f3e-3c2b1a0d9e02"
	existing := []Choice{{ID: first, Key: "a"}, {ID: second, Key: "b"}}
	if ids, keys, err := colors.ordered(existing, []string{second, first}); err != nil || ids[0] != second || keys[0] != "b" {
		t.Fatal(ids, keys, err)
	}
	for _, written := range [][]string{{first}, {first, first}, {first, second, "x"}} {
		if _, _, err := colors.ordered(existing, written); err == nil {
			t.Fatal(written)
		}
	}
}

func TestPackagesAreChecked(t *testing.T) {
	var issues portable.Issues
	colors.Check([]Entry{{Key: "a", Name: "Azul"}, {Key: "a", Name: " "}, {Key: "b", Name: "Vermelho"}}, "", &issues)
	if len(issues) != 4 || issues[0].Code != "too_many_colors" || issues[2].Path != "1.name" {
		t.Fatal(issues)
	}
}
