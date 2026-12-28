package media

import (
	"net/http"

	"aphel/access"
	"aphel/httpapi"
	"aphel/module"
	"aphel/record"
)

const guardPriority = 20

var Module = module.Module{
	Key:         "media",
	Name:        "Media library",
	Description: "Library of images and files with alternative text, caption, credit and focal point, reused by any record without uploading again",
	Permissions: []access.Definition{
		{Permission: canRead, Roles: []string{"admin", "manager", "member"}},
		{Permission: canManage, Roles: []string{"admin", "manager"}},
	},
	Entities:   entities(),
	Extensions: []any{&record.Hooks{Priority: guardPriority, Types: []string{asset}, Deleting: keepUsed}},
	Routes: func(r *httpapi.Group) {
		r.Get("/media/assets/{id}/usage", func(w http.ResponseWriter, r *http.Request) error {
			return httpapi.Respond(w, http.StatusOK)(usageOf(r.Context(), r.PathValue("id")))
		})
	},
}
