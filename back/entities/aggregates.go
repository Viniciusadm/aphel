package entities

import (
	"net/http"

	"aphel/httpapi"
	"aphel/query"
)

func aggregate(w http.ResponseWriter, r *http.Request) error {
	wanted, err := httpapi.Body[query.Aggregate](w, r)
	if err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(query.RunAggregate(r.Context(), &wanted))
}

func describeAggregate(w http.ResponseWriter, r *http.Request) error {
	return httpapi.Respond(w, http.StatusOK)(query.DescribeAggregate(r.Context(), r.PathValue("record_type")))
}
