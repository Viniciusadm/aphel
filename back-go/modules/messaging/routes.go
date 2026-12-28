package messaging

import (
	"net/http"

	"aphel/httpapi"
)

type searched struct {
	Search *string `query:"search"`
}

func routes(r *httpapi.Group) {
	channelRoutes(r)
	conversationRoutes(r)
	transferRoutes(r)
	optOutRoutes(r)
	r.Open(http.MethodGet, "/public/messaging/channels/{channel_id}/webhook", verifyWebhook)
	r.Open(http.MethodPost, "/public/messaging/channels/{channel_id}/webhook", receiveWebhook)
}

func channelRoutes(r *httpapi.Group) {
	r.Get("/messaging/providers", httpapi.Listing(listProviders))
	r.Get("/messaging/channels", func(w http.ResponseWriter, r *http.Request) error {
		found, err := listChannels(r.Context())
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, httpapi.Page{Number: 1, Size: max(len(found), 1)}, len(found), found)
	})
	r.Post("/messaging/channels", httpapi.Taking(http.StatusCreated, createChannel))
	r.Get("/messaging/channels/{id}", httpapi.Finding("id", getChannel))
	r.Put("/messaging/channels/{id}", httpapi.Changing(http.StatusOK, "id", updateChannel))
	r.Delete("/messaging/channels/{id}", httpapi.Removing("id", removeChannel))
	r.Post("/messaging/channels/{id}/test", httpapi.Finding("id", testChannel))
}

func conversationRoutes(r *httpapi.Group) {
	r.Get("/messaging/conversations", func(w http.ResponseWriter, r *http.Request) error {
		found, total, page, err := listConversations(r.Context(), r.URL.Query())
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Get("/messaging/conversations/{id}", httpapi.Finding("id", getConversation))
	r.Post("/messaging/conversations/{id}/messages", httpapi.Changing(http.StatusAccepted, "id", reply))
	r.Get("/messaging/conversations/{id}/messages/{message_id}/html", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(formatted(r.Context(), r.PathValue("id"), r.PathValue("message_id")))
	})
	r.Put("/messaging/conversations/{id}/assignee", httpapi.Changing(http.StatusOK, "id", assign))
	r.Post("/messaging/conversations/{id}/take-over", httpapi.Finding("id", takeOver))
	r.Put("/messaging/conversations/{id}/status", httpapi.Changing(http.StatusOK, "id", changeStatus))
	r.Put("/messaging/conversations/{id}/links", httpapi.Changing(http.StatusOK, "id", linkRecords))
	r.Post("/messaging/conversations/{id}/read", httpapi.Removing("id", markConversationRead))
	r.Get("/messaging/mailboxes", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(listMailboxes(r.Context(), r.URL.Query().Get("records")))
	})
	r.Get("/messaging/attachments/{id}", func(w http.ResponseWriter, r *http.Request) error {
		return serveAttachment(w, r, r.PathValue("id"))
	})
}

func transferRoutes(r *httpapi.Group) {
	r.Get("/messaging/transfer-targets", httpapi.Listing(transferTargets))
	r.Post("/messaging/conversations/{id}/transfer", httpapi.Changing(http.StatusOK, "id", transferConversation))
	r.Post("/messaging/conversations/{id}/transfer/undo", httpapi.Finding("id", undoTransfer))
}

func optOutRoutes(r *httpapi.Group) {
	r.Get("/communication/opt-outs", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		wanted, err := httpapi.Query[searched](r)
		if err != nil {
			return err
		}
		found, total, err := listOptOuts(r.Context(), textOr(wanted.Search), page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post("/communication/opt-outs", httpapi.Taking(http.StatusCreated, createOptOut))
	r.Delete("/communication/opt-outs/{id}", httpapi.Removing("id", removeOptOut))
}
