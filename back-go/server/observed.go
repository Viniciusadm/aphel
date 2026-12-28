package server

import (
	"net/http"

	"aphel/system"
)

var responses system.Responses

func counted(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := &recorder{ResponseWriter: w}
		next.ServeHTTP(answer, r)
		responses.Count(answer.status)
	})
}
