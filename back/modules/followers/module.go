package followers

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/contracts/dashboard"
	"aphel/contracts/followers"
	"aphel/contracts/notifications"
	"aphel/httpapi"
	"aphel/module"
	"aphel/outbox"
)

const activityKind = "followed_record_activity"

var Module = module.Module{
	Key:         "followers",
	Name:        "Followers",
	Description: "Following registered records and owner-provided events",
	Routes:      routes,
	Tables:      []string{"record_followers", "follower_settings"},
	Consumers:   []outbox.Consumer{{Name: "followers.owners", When: concernsOwner, Consume: followAsOwner}},
	Extensions: append([]any{
		notifications.FollowerSource(findFollowerIDs),
		dashboard.ActivityScope(activity{}),
		notifications.Definition{Kind: activityKind, Channels: notifications.Channels},
		&notifications.Texts{Headline: headline},
		&notifications.Source{Key: "followers.activity", Order: 100, When: announces, Intents: activityIntents},
	}, operations...),
	Migrations: []module.Migration{
		{Version: 1, Description: "create record followers", File: "0001_create_record_followers.sql"},
		{Version: 2, Description: "create follower settings and drop owner follows", File: "0002_create_follower_settings.sql"},
	},
}

type followedQuery struct {
	RecordType *string `query:"record_type"`
}

type Settings struct {
	AutoFollowOwned bool `json:"auto_follow_owned"`
}

func routes(r *httpapi.Group) {
	r.Get("/records/{record_type}/{record_id}/followers", onRecord(listFollowers))
	r.Post("/records/{record_type}/{record_id}/follow", onRecord(follow))
	r.Delete("/records/{record_type}/{record_id}/follow", onRecord(unfollow))
	r.Get("/me/followed-records", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.Query[followedQuery](r)
		if err != nil {
			return err
		}
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, err := followedRecords(r.Context(), query.RecordType)
		if err != nil {
			return err
		}
		return httpapi.Paginate(w, page, found)
	})
	r.Get("/me/follow-settings", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(ownSettings(r.Context()))
	})
	r.Put("/me/follow-settings", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[Settings](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(changeSettings(r.Context(), request))
	})
}

func onRecord(work func(ctx context.Context, subject followers.Subject) (*followers.Following, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(work(r.Context(), followers.Subject{RecordType: r.PathValue("record_type"), RecordID: r.PathValue("record_id")}))
	}
}

func asPerson(work func(ctx context.Context, subject followers.Subject) (*followers.Following, error)) func(context.Context, followers.Subject) (*followers.Following, error) {
	return func(ctx context.Context, subject followers.Subject) (*followers.Following, error) {
		if _, err := access.Person(ctx); err != nil {
			return nil, err
		}
		return work(ctx, subject)
	}
}

var operations = []any{
	module.Handle(followers.List, module.Spec{
		Description: "Followers of a record the actor can read: { record_type, record_id } -> { record_type, record_id, following, total, followers }",
		Effect:      module.Reads,
	}, listFollowers),
	module.Handle(followers.Follow, module.Spec{
		Description: "Make the acting user follow a record (needs a user actor): { record_type, record_id }",
		Effect:      module.Writes, Durable: true,
	}, asPerson(follow)),
	module.Handle(followers.Unfollow, module.Spec{
		Description: "Make the acting user stop following a record (needs a user actor): { record_type, record_id }",
		Effect:      module.Writes, Durable: true,
	}, asPerson(unfollow)),
}
