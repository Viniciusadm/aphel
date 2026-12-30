package quotes

import (
	"bytes"
	"context"
	"net/http"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/files"
	"aphel/httpapi"
	"aphel/limit"
	"aphel/module"
	"aphel/native"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const quoteID = "quote_id"

var (
	viewLimit    = limit.Limiter{Scope: "quotes.public_view", Limit: 120, Window: time.Minute}
	addressLimit = limit.Limiter{Scope: "quotes.public_answer_address", Limit: 20, Window: time.Hour}
	linkLimit    = limit.Limiter{Scope: "quotes.public_answer_link", Limit: 10, Window: time.Hour}
)

func routes(r *httpapi.Group) {
	const every, one = "/quotes", "/quotes/{quote_id}"
	r.Get(every, list)
	r.Post(every, func(w http.ResponseWriter, r *http.Request) error {
		input, err := readInput(w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), input))
	})
	r.Get(one, func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(get(r.Context(), r.PathValue(quoteID)))
	})
	r.Patch(one, revise)
	r.Delete(one, httpapi.Removing(quoteID, remove))
	r.Get(one+"/versions", httpapi.Finding(quoteID, versions))
	r.Post(one+"/versions", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusCreated)(shown(r.Context())(newVersion(r.Context(), r.PathValue(quoteID))))
	})
	r.Post(one+"/submit", httpapi.Changing(http.StatusOK, quoteID, func(ctx context.Context, id string, request submitRequest) (record.Values, error) {
		return shown(ctx)(submit(ctx, id, &request))
	}))
	r.Post(one+"/send", httpapi.Changing(http.StatusOK, quoteID, func(ctx context.Context, id string, request sendRequest) (record.Values, error) {
		return shown(ctx)(send(ctx, id, &request))
	}))
	r.Post(one+"/accept", httpapi.Changing(http.StatusOK, quoteID, func(ctx context.Context, id string, request acceptRequest) (record.Values, error) {
		return shown(ctx)(accept(ctx, id, &request))
	}))
	r.Get(one+"/pdf", download)
	r.Get(one+"/link", httpapi.Finding(quoteID, linkOf))
	r.Get("/deals/{deal_id}/quotes", httpapi.Finding("deal_id", quotesOfDeal))
	settingsRoutes(r)
	publicRoutes(r)
}

func settingsRoutes(r *httpapi.Group) {
	r.Get("/quote-settings", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(getSettings(r.Context()))
	})
	r.Patch("/quote-settings", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[settingsRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updateSettings(r.Context(), expected, &request))
	})
}

func publicRoutes(r *httpapi.Group) {
	const link, token = "/public/quotes/{token}", "token"
	r.Open(http.MethodGet, link, func(w http.ResponseWriter, r *http.Request) error {
		ctx, err := guest(r, viewLimit)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(view(ctx, r.PathValue(token)))
	})
	r.Open(http.MethodPost, link+"/accept", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[publicAccept](w, r)
		if err != nil {
			return err
		}
		ctx, err := answering(r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(acceptAsGuest(ctx, r.PathValue(token), &request, httpapi.UserAgent(r)))
	})
	r.Open(http.MethodPost, link+"/reject", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[publicReject](w, r)
		if err != nil {
			return err
		}
		ctx, err := answering(r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(rejectAsGuest(ctx, r.PathValue(token), &request))
	})
}

const tooMany = "too many attempts; wait a little and try again"

func guest(r *http.Request, limiter limit.Limiter) (context.Context, error) {
	ctx, address := access.With(r.Context(), access.System()), "unknown"
	if known := change.From(ctx).IP; known != nil {
		address = *known
	}
	return ctx, limiter.Check(ctx, address, tooMany)
}

func answering(r *http.Request) (context.Context, error) {
	ctx, err := guest(r, addressLimit)
	if err != nil {
		return nil, err
	}
	token := r.PathValue("token")
	return ctx, linkLimit.Check(ctx, chosen(&token), tooMany)
}

type listQuery struct {
	Versions *bool `query:"include_versions"`
}

func list(w http.ResponseWriter, r *http.Request) error {
	wanted, page, err := query.FromRequest(r)
	if err != nil {
		return err
	}
	narrowed, err := httpapi.Query[listQuery](r)
	if err != nil {
		return err
	}
	if narrowed.Versions == nil || !*narrowed.Versions {
		current := query.Where("is_current", query.Eq, true)
		if wanted.Filter != nil {
			current = query.And(*wanted.Filter, *current)
		}
		wanted.Filter = current
	}
	items, total, err := records.RoutedRows(r.Context(), kind, wanted)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, items)
}

func readInput(w http.ResponseWriter, r *http.Request) (*records.Input, error) {
	request, err := httpapi.Body[request](w, r)
	if err != nil {
		return nil, err
	}
	owner, err := native.EntityOf(r.Context(), kind)
	if err != nil {
		return nil, err
	}
	return request.Input(owner), nil
}

func detailOf(ctx context.Context, id string) (record.Values, error) {
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	found, err := records.Listed(ctx, owner, []string{id})
	if err == nil && len(found) == 0 {
		err = missing()
	}
	if err != nil {
		return nil, err
	}
	return found[0], nil
}

func shown(ctx context.Context) func(string, error) (record.Values, error) {
	return func(id string, err error) (record.Values, error) {
		if err != nil {
			return nil, err
		}
		return detailOf(ctx, id)
	}
}

func create(ctx context.Context, input *records.Input) (record.Values, error) {
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	return shown(ctx)(records.Create(ctx, owner, input))
}

func get(ctx context.Context, written string) (record.Values, error) {
	if err := access.Require(ctx, crm.ReadQuotes); err != nil {
		return nil, err
	}
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	id, _ := clock.ParseID(written)
	found, err := records.Load(ctx, owner, id)
	if err == nil && found == nil {
		err = missing()
	}
	return found, err
}

func revise(w http.ResponseWriter, r *http.Request) error {
	expected, err := httpapi.ExpectedVersion(r)
	if err != nil {
		return err
	}
	input, err := readInput(w, r)
	if err != nil {
		return err
	}
	input.Expected = expected
	ctx := r.Context()
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return err
	}
	err = records.Update(ctx, owner, r.PathValue(quoteID), input)
	id, _ := clock.ParseID(r.PathValue(quoteID))
	return httpapi.Respond(w, http.StatusOK)(shown(ctx)(id, err))
}

func remove(ctx context.Context, id string) error {
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return err
	}
	return records.Delete(ctx, owner, id)
}

func versions(ctx context.Context, id string) ([]versionView, error) {
	known, err := find(ctx, crm.ReadQuotes, id)
	if err != nil {
		return nil, err
	}
	found, err := readVersions(ctx, known.Number)
	listed := make([]versionView, len(found))
	for index := range found {
		listed[index] = found[index].view()
	}
	return listed, err
}

func quotesOfDeal(ctx context.Context, written string) ([]record.Values, error) {
	if err := access.Require(ctx, crm.ReadQuotes); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, dealMissing()
	}
	if _, err := findDeal(ctx, id); err != nil {
		return nil, err
	}
	found, err := ofDeal(ctx, id)
	if err != nil || len(found) == 0 {
		return []record.Values{}, err
	}
	ids := make([]string, len(found))
	for index := range found {
		ids[index] = found[index].ID
	}
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	return records.Routed(ctx, owner, ids)
}

func download(w http.ResponseWriter, r *http.Request) error {
	file, err := printed(r.Context(), r.PathValue(quoteID))
	if err != nil {
		return err
	}
	w.Header().Set("Content-Disposition", files.Disposition(file.Name))
	w.Header().Set("Cache-Control", "private, no-store")
	files.Stream(w, r, file.Type, int64(len(file.Content)), bytes.NewReader(file.Content))
	return nil
}

type targeted struct {
	ID string `json:"id"`
}

type submitInput struct {
	targeted
	submitRequest
}

type sendInput struct {
	targeted
	sendRequest
}

type acceptInput struct {
	targeted
	acceptRequest
}

var operations = []any{
	module.Handle(module.Operation[submitInput, record.Values]{Key: "quotes.submit"}, module.Spec{
		Description: "Send a draft quote for approval (approved right away when no policy applies): { id, comment? }", Effect: module.Writes, Durable: true,
	}, func(ctx context.Context, input submitInput) (record.Values, error) {
		return shown(ctx)(submit(ctx, input.ID, &input.submitRequest))
	}),
	module.Handle(module.Operation[sendInput, record.Values]{Key: "quotes.send"}, module.Spec{
		Description: "Queue the quote link e-mail to the customer: { id, to?: [{ address, name? }], cc?: [{ address, name? }], subject?, body_html?, mailbox_id? }",
		Effect:      module.Writes, Durable: true,
	}, func(ctx context.Context, input sendInput) (record.Values, error) {
		return shown(ctx)(send(ctx, input.ID, &input.sendRequest))
	}),
	module.Handle(module.Operation[acceptInput, record.Values]{Key: "quotes.accept"}, module.Spec{
		Description: "Record the acceptance of a quote on behalf of the customer: { id, name?, email?, note? }", Effect: module.Writes, Durable: true,
	}, func(ctx context.Context, input acceptInput) (record.Values, error) {
		return shown(ctx)(accept(ctx, input.ID, &input.acceptRequest))
	}),
	module.Handle(module.Operation[targeted, record.Values]{Key: "quotes.new_version"}, module.Spec{
		Description: "Create a new version of the current quote: { id }", Effect: module.Writes, Durable: true,
	}, func(ctx context.Context, input targeted) (record.Values, error) {
		return shown(ctx)(newVersion(ctx, input.ID))
	}),
}
