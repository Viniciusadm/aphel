package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRouter(t *testing.T) {
	named := func(name string, variables ...string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			answer := name
			for _, variable := range variables {
				answer += " " + r.PathValue(variable)
			}
			w.Write([]byte(answer))
		})
	}
	router := NewRouter(named("fallback"))
	router.Handle("GET", "/tags", named("list"))
	router.Handle("POST", "/tags", named("create"))
	router.Handle("GET", "/tags/{id}", named("one", "id"))
	router.Handle("GET", "/tags/groups", named("groups"))
	router.Handle("GET", "/tags/groups/{key}/items", named("items", "key"))
	router.Handle("GET", "/tags/{id}/history", named("history", "id"))
	router.Handle("GET", "/files/{*path}", named("file", "path"))

	for _, example := range []struct {
		method, path string
		status       int
		answer       string
		allow        string
	}{
		{"GET", "/tags", 200, "list", ""},
		{"HEAD", "/tags", 200, "list", ""},
		{"GET", "/tags/groups", 200, "groups", ""},
		{"GET", "/tags/7", 200, "one 7", ""},
		{"GET", "/tags/a%2Fb", 200, "one a/b", ""},
		{"GET", "/tags/groups/history", 200, "history groups", ""},
		{"GET", "/tags/groups/x/items", 200, "items x", ""},
		{"GET", "/files/a/b.png", 200, "file a/b.png", ""},
		{"GET", "/files/", 200, "fallback", ""},
		{"GET", "/tags/", 200, "fallback", ""},
		{"GET", "/none", 200, "fallback", ""},
		{"PUT", "/tags", 405, "", "GET,HEAD,POST"},
	} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(example.method, example.path, nil))
		if recorder.Code != example.status || recorder.Body.String() != example.answer || recorder.Header().Get("Allow") != example.allow {
			t.Errorf("%s %s: got %d %q allow %q", example.method, example.path, recorder.Code, recorder.Body, recorder.Header().Get("Allow"))
		}
	}
}
