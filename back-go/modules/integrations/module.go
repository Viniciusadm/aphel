package integrations

import (
	"net/http"

	"aphel/access"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
	"aphel/system"
)

const integrationsTable = "integrations"

var Module = module.Module{
	Key:         "integrations",
	Name:        "Integrations",
	Description: "Integration center: connection cards contributed by modules (webhooks, channels, AI, single sign-on) and a provider framework with configuration, connection test and activation",
	Tables:      []string{integrationsTable},
	Migrations:  []module.Migration{{Version: 1, Description: "create integrations", File: "0001_create_integrations.sql"}},
	Extensions:  []any{system.FailureSource(failures)},
	Routes:      routes,
}

type configureBody struct {
	_      payload.Strict
	Config map[string]any `json:"config"`
	Clear  []string       `json:"clear_secrets,default"`
}

type testBody struct {
	_         payload.Strict
	SendEmail bool `json:"send_test_email,default"`
}

func routes(r *httpapi.Group) {
	r.Get("/integrations", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)([]any{}, access.Require(r.Context(), access.SettingsManage))
	})
	const one = "/integrations/{provider}"
	r.Get(one, unknownProvider)
	r.Put(one, func(w http.ResponseWriter, r *http.Request) error {
		if _, err := httpapi.ExpectedVersion(r); err != nil {
			return err
		}
		return withBody[configureBody](w, r)
	})
	r.Delete(one, unknownProvider)
	r.Post(one+"/test", withBody[testBody])
	r.Post(one+"/activate", unknownProvider)
	r.Post(one+"/deactivate", unknownProvider)
}

func unknownProvider(_ http.ResponseWriter, r *http.Request) error {
	if err := access.Require(r.Context(), access.SettingsManage); err != nil {
		return err
	}
	return fault.New(fault.NotFound, "integration_provider_not_found", "integration provider was not found")
}

func withBody[T any](w http.ResponseWriter, r *http.Request) error {
	if _, err := httpapi.Body[T](w, r); err != nil {
		return err
	}
	return unknownProvider(w, r)
}
