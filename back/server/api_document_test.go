package server

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"aphel/identity"
	"aphel/module"
	"aphel/modules"
	"aphel/openapi"
)

var (
	parameter   = regexp.MustCompile(`\{[^}]*\}`)
	ofThePlugin = regexp.MustCompile(` /api/v1/(public/)?(p|wasm-runtime)/\{\}/\{\}$`)
)

func TestTheDocumentDescribesTheRoutes(t *testing.T) {
	app, err := module.NewApp(modules.All()...)
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(openapi.Platform, &document); err != nil {
		t.Fatal(err)
	}
	described := map[string]bool{}
	for path, methods := range document.Paths {
		for method := range methods {
			described[strings.ToUpper(method)+" "+parameter.ReplaceAllString(path, "{}")] = true
		}
	}
	served := map[string]bool{}
	routes := (&Server{App: app}).routes(&identity.Gate{App: app})
	for path, methods := range routes.Patterns() {
		for _, method := range methods {
			served[method+" "+parameter.ReplaceAllString(path, "{}")] = true
		}
	}
	for _, route := range missing(described, served) {
		t.Errorf("%s is described and not served", route)
	}
	for _, route := range missing(served, described) {
		if strings.Contains(route, " /api/v1/") && !ofThePlugin.MatchString(route) {
			t.Errorf("%s is served and not described", route)
		}
	}
}

func missing(wanted, known map[string]bool) (found []string) {
	for route := range wanted {
		if !known[route] {
			found = append(found, route)
		}
	}
	slices.Sort(found)
	return found
}
