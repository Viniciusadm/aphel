package duplicates

import (
	"slices"
	"strings"

	"aphel/text"
)

const similarEnough = 0.85

var companySuffixes = []string{"ltda", "me", "mei", "epp", "eireli", "sa", "s a", "cia", "inc", "llc", "ltd", "corp"}

func companyName(written string) string {
	name := text.NormalizeName(written)
	for {
		rest := ""
		for _, suffix := range companySuffixes {
			if short, found := strings.CutSuffix(name, " "+suffix); found {
				rest = strings.TrimRight(short, " ")
				break
			}
		}
		if rest == "" {
			return name
		}
		name = rest
	}
}

func distance(left, right []rune) int {
	previous, current := make([]int, len(right)+1), make([]int, len(right)+1)
	for index := range previous {
		previous[index] = index
	}
	for row, letter := range left {
		current[0] = row + 1
		for column, other := range right {
			cost := 1
			if letter == other {
				cost = 0
			}
			current[column+1] = min(previous[column+1]+1, current[column]+1, previous[column]+cost)
		}
		previous, current = current, previous
	}
	return previous[len(right)]
}

func similarity(left, right string) float64 {
	first, second := []rune(left), []rune(right)
	longest := max(len(first), len(second))
	if longest == 0 {
		return 0
	}
	return 1 - float64(distance(first, second))/float64(longest)
}

func sorted(name string) string {
	words := strings.Fields(name)
	slices.Sort(words)
	return strings.Join(words, " ")
}

func similar(left, right string) bool {
	switch {
	case left == "" || right == "":
		return false
	case left == right:
		return true
	}
	return similarity(left, right) >= similarEnough || similarity(sorted(left), sorted(right)) >= similarEnough
}
