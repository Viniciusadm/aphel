package microsoft

import (
	"context"
	"slices"
	"strings"

	"aphel/contracts/mailboxes"
	"aphel/contracts/remote_calendar"
	"aphel/contracts/sso"
	"aphel/contracts/work_account"
	"aphel/fault"
	"aphel/module"
	"aphel/oauth"
)

const (
	key           = "microsoft"
	loginHost     = "https://login.microsoftonline.com"
	graphOrigin   = "https://graph.microsoft.com/"
	graphURL      = graphOrigin + "v1.0"
	calendarScope = graphOrigin + "Calendars.ReadWrite"
	readScope     = graphOrigin + "Mail.Read"
	sendScope     = graphOrigin + "Mail.Send"
	profileScope  = graphOrigin + "User.Read"

	tenantSetting = "tenant"
	usualTenant   = "organizations"
	longestTenant = 100
)

var (
	openTenants = []string{"common", "organizations", "consumers"}
	identity    = []string{"openid", "email", "profile", "offline_access"}
	mailScopes  = append(slices.Clone(identity), readScope, sendScope, profileScope)
	agenda      = append(slices.Clone(identity), calendarScope)
	consent     = []oauth.Parameter{{Name: "prompt", Value: "consent"}}
)

var account = work_account.New(
	&sso.Provider{
		Key: key, Parameters: []oauth.Parameter{{Name: "prompt", Value: "select_account"}}, Email: verifiedEmail, Issued: issued,
		Label: func(module.Settings) string { return "Microsoft" },
		Endpoints: func(_ context.Context, settings module.Settings) (*oauth.Endpoints, error) {
			host := loginHost + "/" + tenantOf(settings) + "/oauth2/v2.0/"
			return &oauth.Endpoints{Authorization: host + "authorize", Token: host + "token"}, nil
		},
	},
	&remote_calendar.Provider{
		Scopes: agenda, Parameters: consent, RefreshScopes: strings.Join(agenda, " "),
		Changes: changes, Create: events.Create, Update: events.Update, Delete: events.Delete, Busy: busy,
	},
	&work_account.Mail{
		OAuth: mailboxes.OAuth{Key: "microsoft.outlook", Scopes: mailScopes, Consent: consent, RefreshScopes: strings.Join(mailScopes, " ")},
		Label: "Outlook (Microsoft 365)", Profile: profile, Page: page, Send: send,
	},
)

var Module = account.Module("Microsoft", "Sign-in with a Microsoft account (Entra ID), meeting sync with Outlook and Outlook mailboxes", []module.Setting{{
	Key: tenantSetting, Label: "Tenant (locatário)", Kind: module.Text, Default: usualTenant,
	Help: "ID do diretório (GUID) para aceitar só a sua empresa, ou organizations para qualquer conta corporativa",
}}, validate)

func validate(settings map[string]any) []fault.Violation {
	found := sso.CheckLogin(settings)
	if written := module.Settings(settings).Text(tenantSetting); written != "" && !validTenant(written) {
		found = append(found, fault.Violation{Field: tenantSetting, Message: "use o ID do diretório, um domínio verificado, organizations ou common"})
	}
	return found
}

func alphanumeric(letter rune) bool {
	return letter >= '0' && letter <= '9' || letter >= 'a' && letter <= 'z' || letter >= 'A' && letter <= 'Z'
}

func validTenant(written string) bool {
	return written != "" && len(written) <= longestTenant && !strings.ContainsFunc(written, func(letter rune) bool { return !alphanumeric(letter) && letter != '-' && letter != '.' })
}

func tenantOf(settings module.Settings) string {
	if written := settings.Text(tenantSetting); validTenant(written) {
		return written
	}
	return usualTenant
}

func isDirectory(written string) bool {
	if len(written) != 36 {
		return false
	}
	for index, letter := range written {
		if dash := index == 8 || index == 13 || index == 18 || index == 23; dash != (letter == '-') || !dash && !strings.ContainsRune("0123456789abcdefABCDEF", letter) {
			return false
		}
	}
	return true
}

func issued(issuer string, _ *oauth.Endpoints, settings module.Settings) bool {
	directory, hosted := strings.CutPrefix(issuer, loginHost+"/")
	directory, versioned := strings.CutSuffix(directory, "/v2.0")
	if !hosted || !versioned || !isDirectory(directory) {
		return false
	}
	configured := tenantOf(settings)
	if isDirectory(configured) {
		return strings.EqualFold(configured, directory)
	}
	return slices.Contains(openTenants, configured) || strings.Contains(configured, ".")
}

func verifiedEmail(claims oauth.Claims, settings module.Settings) (string, error) {
	if email := claims.Text("email"); claims.Flag("xms_edov") && email != "" {
		return email, nil
	}
	if name := claims.Text("preferred_username"); name != "" && sso.LoginOf(settings).Covers(name) {
		return name, nil
	}
	return "", sso.NotVerified("Microsoft did not confirm the e-mail and the account is outside the configured domains")
}
