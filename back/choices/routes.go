package choices

import (
	"net/http"

	"aphel/httpapi"
)

func (l *List) Routes(r *httpapi.Group) {
	one := l.Path + "/{" + l.Param + "}"
	r.Get(l.Path, func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[struct {
			Inactive *bool `query:"include_inactive"`
		}](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(l.list(r.Context(), wanted.Inactive != nil && *wanted.Inactive))
	})
	r.Post(l.Path, httpapi.Taking(http.StatusCreated, l.create))
	r.Put(l.Path+"/order", httpapi.Taking(http.StatusOK, l.reorder))
	r.Patch(one, func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[updateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(l.update(r.Context(), r.PathValue(l.Param), expected, request))
	})
	r.Delete(one, httpapi.Removing(l.Param, l.remove))
}
