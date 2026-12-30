package notifications

import (
	"net/http"

	"aphel/contracts/notifications"
	"aphel/httpapi"
	"aphel/identity"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
)

var Module = module.Module{
	Key:    "notifications",
	Name:   "Notifications",
	Routes: routes,
	Tables: []string{"notifications", "notification_preferences", "push_subscriptions", "notification_phones"},
	Jobs: map[string]jobs.Handler{
		emailJob: deliverEmail, pushJob: deliverPush, messageJob: deliverMessage, digestJob: sendDigests, purgeJob: purge,
	},
	Schedules: []jobs.Schedule{
		{Kind: digestJob, Cron: "0 0 * * * *", MaxAttempts: 1},
		{Kind: purgeJob, Cron: "0 30 4 * * *", MaxAttempts: 1},
	},
	Consumers: []outbox.Consumer{{Name: "notifications.events", Accepts: ownEvent, When: wantedBySources, Consume: consume}},
	Contracts: []module.Contract{notifications.Contract},
	Extensions: []any{
		notifications.Delivery(delivery{}), identity.RevocationListener(revoked{}), notifications.UserPhone(activePhone),
		notifications.Definition{Kind: notifications.DailyDigest, Channels: []notifications.Channel{notifications.Email}},
	},
	Migrations: []module.Migration{
		{Version: 1, Description: "create notifications", File: "0730_create_notifications.sql"},
		{Version: 2, Description: "create notification preferences", File: "0731_create_notification_preferences.sql"},
		{Version: 3, Description: "create push subscriptions", File: "2711_create_push_subscriptions.sql"},
		{Version: 4, Description: "add notifications pushed at", File: "2712_add_notifications_pushed_at.sql"},
		{Version: 5, Description: "create notification phones", File: "2713_create_notification_phones.sql"},
	},
}

func routes(r *httpapi.Group) {
	r.Get("/notifications", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.CheckedQuery[inboxQuery](r)
		if err != nil {
			return err
		}
		page, err := listInbox(r.Context(), query)
		if err != nil {
			return err
		}
		return httpapi.JSON(w, http.StatusOK, page)
	})
	r.Get("/notifications/unread-count", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(unreadCount(r.Context()))
	})
	r.Post("/notifications/read-all", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(readAll(r.Context()))
	})
	r.Post("/notifications/{notification_id}/read", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, read(r.Context(), r.PathValue("notification_id")))
	})
	r.Get("/notifications/preferences", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(ownPreferences(r.Context()))
	})
	r.Put("/notifications/preferences", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[Preferences](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updatePreferences(r.Context(), request))
	})
	r.Get("/notifications/phone", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(ownPhone(r.Context()))
	})
	r.Put("/notifications/phone", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[SavePhoneRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(savePhone(r.Context(), request))
	})
	pushRoutes(r.Personal())
}

func pushRoutes(r *httpapi.Group) {
	r.Get("/notifications/push/public-key", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(publicKey(r.Context()))
	})
	r.Post("/notifications/push/subscriptions", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[SubscribeRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Done(w, subscribe(r.Context(), request))
	})
	r.Post("/notifications/push/subscriptions/unsubscribe", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[UnsubscribeRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Done(w, unsubscribe(r.Context(), request.Endpoint))
	})
}
