package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
)

var (
	position = regexp.MustCompile(`\[\d+\]`)
	uuid     = regexp.MustCompile(`[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}`)
)

type Accepted struct {
	path     string
	scenario string
	learning bool
	known    map[string]map[string][]string
}

func loadAccepted(path string, learning bool) (*Accepted, error) {
	accepted := &Accepted{path: path, learning: learning, known: map[string]map[string][]string{}}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return accepted, nil
	}
	if err != nil {
		return nil, err
	}
	return accepted, json.Unmarshal(raw, &accepted.known)
}

func (d Difference) kind() string {
	parts := strings.Split(position.ReplaceAllString(uuid.ReplaceAllString(d.Path, "*"), "[*]"), ".")
	for index, part := range parts {
		if part != "" && strings.Trim(part, "0123456789") == "" {
			parts[index] = "*"
		}
	}
	path := strings.Join(parts, ".")
	if d.Path == "status" {
		left, _, _ := strings.Cut(d.Left, " ")
		right, _, _ := strings.Cut(d.Right, " ")
		return path + " " + left + " " + right
	}
	return path
}

func (a *Accepted) split(title string, differences []Difference) (refused, accepted []Difference) {
	known := a.known[a.scenario][title]
	everywhere := a.known["*"]["*"]
	for _, difference := range differences {
		if slices.Contains(known, difference.kind()) || slices.Contains(everywhere, difference.kind()) {
			accepted = append(accepted, difference)
		} else {
			refused = append(refused, difference)
		}
	}
	if !a.learning || len(refused) == 0 {
		return refused, accepted
	}
	for _, difference := range refused {
		known = append(known, difference.kind())
	}
	slices.Sort(known)
	if a.known[a.scenario] == nil {
		a.known[a.scenario] = map[string][]string{}
	}
	a.known[a.scenario][title] = slices.Compact(known)
	return refused, accepted
}

func (a *Accepted) save() error {
	if !a.learning {
		return nil
	}
	written, err := json.MarshalIndent(a.known, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(a.path, append(written, '\n'), 0o644)
}
