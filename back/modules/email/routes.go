package email

import (
	"context"
	"encoding/base64"
	"log/slog"
	"net/http"

	"aphel/access"
	"aphel/change"
	contract "aphel/contracts/email"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/payload"
)

func routes(r *httpapi.Group) {
	mailboxRoutes(r)
	threadRoutes(r)
	settingsRoutes(r)
	templateRoutes(r)
	messageRoutes(r)
	publicRoutes(r)
}

func filtered[Q, T any](list func(context.Context, Q) (T, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.CheckedQuery[Q](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(list(r.Context(), wanted))
	}
}

func paged[Q any](list func(ctx context.Context, wanted Q, page httpapi.Page) ([]*Thread, int, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		wanted, err := httpapi.CheckedQuery[Q](r)
		if err != nil {
			return err
		}
		found, total, err := list(r.Context(), wanted, page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	}
}

func mailboxRoutes(r *httpapi.Group) {
	r.Get("/mailboxes/providers", httpapi.Listing(providerInfos))
	r.Get("/mailboxes", httpapi.Listing(listMailboxes))
	r.Post("/mailboxes", httpapi.Taking(http.StatusCreated, connectMailbox))
	r.Get("/mailboxes/{mailbox_id}", httpapi.Finding("mailbox_id", getMailbox))
	r.Patch("/mailboxes/{mailbox_id}", httpapi.Changing(http.StatusOK, "mailbox_id", updateMailbox))
	r.Delete("/mailboxes/{mailbox_id}", httpapi.Removing("mailbox_id", disconnectMailbox))
	r.Post("/mailboxes/{mailbox_id}/test", httpapi.Finding("mailbox_id", testMailbox))
	r.Post("/mailboxes/{mailbox_id}/sync", func(w http.ResponseWriter, r *http.Request) error {
		if err := requestSync(r.Context(), r.PathValue("mailbox_id")); err != nil {
			return err
		}
		w.WriteHeader(http.StatusAccepted)
		return nil
	})
}

type threadsQuery struct {
	RecordType string `query:"record_type"`
	RecordID   string `query:"record_id"`
}

type mineQuery struct {
	MailboxID *string `query:"mailbox_id"`
}

func threadRoutes(r *httpapi.Group) {
	r.Get("/email-threads", paged(func(ctx context.Context, wanted threadsQuery, page httpapi.Page) ([]*Thread, int, error) {
		return listOfRecord(ctx, wanted.RecordType, wanted.RecordID, page)
	}))
	r.Get("/email-threads/mine", paged(func(ctx context.Context, wanted mineQuery, page httpapi.Page) ([]*Thread, int, error) {
		return listMine(ctx, wanted.MailboxID, page)
	}))
	r.Get("/email-threads/{thread_id}", httpapi.Finding("thread_id", getThread))
	r.Patch("/email-threads/{thread_id}", httpapi.Changing(http.StatusOK, "thread_id", func(ctx context.Context, id string, request VisibilityRequest) (*Detail, error) {
		return chooseVisibility(ctx, id, request.Visibility)
	}))
	r.Post("/email-threads/{thread_id}/links", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[LinkRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(addLink(r.Context(), r.PathValue("thread_id"), request.RecordType, request.RecordID))
	})
	r.Delete("/email-threads/{thread_id}/links/{record_type}/{record_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, removeLink(r.Context(), r.PathValue("thread_id"), r.PathValue("record_type"), r.PathValue("record_id")))
	})
	r.Get("/email-messages/{message_id}/attachments/{attachment_id}", func(w http.ResponseWriter, r *http.Request) error {
		return serveAttachment(w, r, r.PathValue("message_id"), r.PathValue("attachment_id"))
	})
}

func settingsRoutes(r *httpapi.Group) {
	r.Get("/email-settings/capture", httpapi.Listing(showCapture))
	r.Put("/email-settings/capture", httpapi.Taking(http.StatusOK, updateCapture))
	r.Get("/email-blocklist", httpapi.Listing(listBlocks))
	r.Post("/email-blocklist", httpapi.Taking(http.StatusCreated, addBlock))
	r.Delete("/email-blocklist/{entry_id}", httpapi.Removing("entry_id", removeBlock))
	r.Get("/email-settings/tracking", httpapi.Listing(showTracking))
	r.Put("/email-settings/tracking", httpapi.Taking(http.StatusOK, updateTracking))
	r.Get("/email-settings/tracking/objections", httpapi.Listing(listObjections))
	r.Post("/email-settings/tracking/objections", httpapi.Taking(http.StatusCreated, addObjection))
	r.Delete("/email-settings/tracking/objections/{objection_id}", httpapi.Removing("objection_id", removeObjection))
}

type templatesQuery struct {
	Scope      *string `query:"scope"`
	RecordType *string `query:"record_type"`
}

type variablesQuery struct {
	RecordType *string `query:"record_type"`
}

func templateRoutes(r *httpapi.Group) {
	r.Get("/email-templates", filtered(func(ctx context.Context, wanted templatesQuery) ([]Template, error) {
		return listTemplates(ctx, wanted.Scope, wanted.RecordType)
	}))
	r.Post("/email-templates", httpapi.Taking(http.StatusCreated, createTemplate))
	r.Get("/email-templates/variables", filtered(func(ctx context.Context, wanted variablesQuery) ([]Variable, error) {
		return listVariables(ctx, wanted.RecordType)
	}))
	r.Get("/email-templates/{template_id}", httpapi.Finding("template_id", getTemplate))
	r.Patch("/email-templates/{template_id}", httpapi.Changing(http.StatusOK, "template_id", updateTemplate))
	r.Delete("/email-templates/{template_id}", httpapi.Removing("template_id", deleteTemplate))
}

type previewRequest struct {
	_          payload.Strict
	TemplateID *string               `json:"template_id"`
	Subject    *string               `json:"subject"`
	HTML       *string               `json:"body_html"`
	Record     *contract.RecordInput `json:"record"`
}

type previewResponse struct {
	Subject string   `json:"subject"`
	HTML    string   `json:"html"`
	Text    string   `json:"text"`
	Missing []string `json:"missing_variables"`
}

func messageRoutes(r *httpapi.Group) {
	r.Post("/emails", httpapi.Taking(http.StatusCreated, func(ctx context.Context, command contract.Send) (*Message, error) { return send(ctx, &command) }))
	r.Post("/emails/preview", httpapi.Taking(http.StatusOK, func(ctx context.Context, request previewRequest) (*previewResponse, error) {
		wanted := &contract.Preview{TemplateID: request.TemplateID, Subject: request.Subject, HTML: request.HTML}
		if request.Record != nil {
			wanted.Record = &change.Ref{Type: request.Record.Type, ID: request.Record.ID}
		}
		rendered, err := preview(ctx, wanted)
		if err != nil {
			return nil, err
		}
		return &previewResponse{rendered.Subject, rendered.HTML, rendered.Text, rendered.Missing}, nil
	}))
	r.Post("/emails/{email_id}/cancel", httpapi.Finding("email_id", cancel))
}

var pixel, _ = base64.StdEncoding.DecodeString("R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAICRAEAOw==")

func publicRoutes(r *httpapi.Group) {
	viewer := func(w http.ResponseWriter, request *http.Request) (id string) {
		_ = r.Member(func(_ http.ResponseWriter, known *http.Request) error {
			if scope, err := access.From(known.Context()); err == nil {
				id = scope.UserID
			}
			return nil
		})(w, request)
		return id
	}
	r.Open(http.MethodGet, openPath+"{token}", func(w http.ResponseWriter, r *http.Request) error {
		if err := recordOpen(access.With(r.Context(), access.System()), r.PathValue("token"), viewer(w, r)); err != nil {
			slog.Warn("failed to record an e-mail open", "error", err)
		}
		header := w.Header()
		header.Set("Content-Type", "image/gif")
		header.Set("Cache-Control", "no-store, no-cache, must-revalidate, private")
		header.Set("Referrer-Policy", "no-referrer")
		_, _ = w.Write(pixel)
		return nil
	})
	r.Open(http.MethodGet, clickPath+"{token}", func(w http.ResponseWriter, r *http.Request) error {
		address, err := recordClick(access.With(r.Context(), access.System()), r.PathValue("token"), viewer(w, r))
		if err != nil {
			return err
		}
		if !safeLocation(address) {
			return fault.New(fault.Internal, "", "stored link is not a valid header")
		}
		header := w.Header()
		header.Set("Location", address)
		header.Set("Cache-Control", "no-store, private")
		header.Set("Referrer-Policy", "no-referrer")
		w.WriteHeader(http.StatusFound)
		return nil
	})
}
