package google

import (
	"context"
	"slices"

	"aphel/contracts/mailboxes"
	"aphel/contracts/remote_calendar"
	"aphel/contracts/sso"
	"aphel/contracts/work_account"
	"aphel/module"
	"aphel/oauth"
)

const (
	key           = "google"
	authorization = "https://accounts.google.com/o/oauth2/v2/auth"
	tokens        = "https://oauth2.googleapis.com/token"
	calendarScope = "https://www.googleapis.com/auth/calendar.events"
	readScope     = "https://www.googleapis.com/auth/gmail.readonly"
	sendScope     = "https://www.googleapis.com/auth/gmail.send"
)

var issuers = []string{"https://accounts.google.com", "accounts.google.com"}

var offline = []oauth.Parameter{{Name: "access_type", Value: "offline"}, {Name: "prompt", Value: "consent"}}

var account = work_account.New(
	&sso.Provider{
		Key: key, Parameters: []oauth.Parameter{{Name: "prompt", Value: "select_account"}}, Email: verifiedEmail,
		Label: func(module.Settings) string { return "Google" },
		Endpoints: func(context.Context, module.Settings) (*oauth.Endpoints, error) {
			return &oauth.Endpoints{Issuer: issuers[0], Authorization: authorization, Token: tokens}, nil
		},
		Issued: func(issuer string, _ *oauth.Endpoints, _ module.Settings) bool {
			return slices.Contains(issuers, issuer)
		},
	},
	&remote_calendar.Provider{
		Scopes: []string{"openid", "email", calendarScope}, Parameters: append(slices.Clone(offline), oauth.Parameter{Name: "include_granted_scopes", Value: "true"}),
		Changes: changes, Create: events.Create, Update: events.Update, Delete: events.Delete, Busy: busy,
	},
	&work_account.Mail{
		OAuth: mailboxes.OAuth{Key: "google.gmail", Scopes: []string{"openid", "email", readScope, sendScope}, Consent: offline},
		Label: "Gmail", Profile: profile, Page: page, Send: send,
	},
)

var Module = account.Module("Google", "Sign-in with Google, meeting sync with Google Calendar and Gmail mailboxes", nil, sso.CheckLogin)

func verifiedEmail(claims oauth.Claims, _ module.Settings) (string, error) {
	if !claims.Flag("email_verified") {
		return "", sso.NotVerified("Google did not confirm the e-mail")
	}
	if email := claims.Text("email"); email != "" {
		return email, nil
	}
	return "", sso.NotVerified("the id token has no e-mail")
}
