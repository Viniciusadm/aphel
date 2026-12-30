package bots

import (
	"net/http"

	"aphel/httpapi"
)

func routes(r *httpapi.Group) {
	const name, one = "id", "/bots/flows/{id}"
	r.Get("/bots/flows", httpapi.Listing(list))
	r.Post("/bots/flows", httpapi.Taking(http.StatusCreated, create))
	r.Put(one, httpapi.Changing(http.StatusOK, name, update))
	r.Delete(one, httpapi.Removing(name, remove))
	r.Get("/bots/sessions", httpapi.Listing(recent))
	r.Get("/bots/conversations/{id}/sessions", httpapi.Finding(name, inConversation))
}
