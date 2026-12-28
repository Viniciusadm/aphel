package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProblems(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	repeated := "func same() {\n"
	for line := range 20 {
		repeated += fmt.Sprintf("\tprintln(%d)\n", line)
	}
	repeated += "}\n"
	write("modules/a/a.go", "package a\n\nimport \"aphel/modules/b\"\n\nvar query = \"SELECT 1\"\n\n"+repeated)
	write("modules/b/store.go", "package b\n\nvar query = \"SELECT 1\"\n\n"+repeated)
	write("modules/b/long.go", "package b\n\nfunc long() {\n"+strings.Repeat("\n", 90)+"}\n")
	sources, err := load(root)
	if err != nil || len(sources) != 3 {
		t.Fatal(len(sources), err)
	}
	var found []string
	for _, one := range sources {
		found = append(append(append(found, sizes(one)...), imports(one)...), statements(one)...)
	}
	found = append(found, copies(sources, 50)...)
	expected := []string{"modules/a/a.go:3: imports the module b", "modules/a/a.go:5: SQL outside a store", "modules/b/long.go:3: long has 92 lines", "words repeat modules/a/a.go"}
	if len(found) != len(expected) {
		t.Fatal(found)
	}
	for index, text := range expected {
		if !strings.Contains(found[index], text) {
			t.Errorf("%q without %q", found[index], text)
		}
	}
}
