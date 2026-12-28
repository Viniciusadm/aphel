package main

import (
	_ "embed"
	"encoding/json"
)

//go:embed pending.json
var pendingList []byte

var notPorted = loadPending(pendingList)

type pendingWork struct {
	consumers map[string]bool
	tables    map[string]bool
}

func loadPending(content []byte) pendingWork {
	var listed struct{ Consumers, Tables []string }
	if err := json.Unmarshal(content, &listed); err != nil {
		panic(err)
	}
	return pendingWork{asSet(listed.Consumers), asSet(listed.Tables)}
}

func asSet(names []string) map[string]bool {
	set := map[string]bool{}
	for _, name := range names {
		set[name] = true
	}
	return set
}
