package identity

import (
	"context"
	"net/http"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/httpapi"
	"aphel/limit"
	"aphel/organization"
)

var pairingLimit = limit.Limiter{Scope: "auth.device_pairing", Limit: 10, Window: 15 * time.Minute}

type tokenQuery struct {
	Owner *string `query:"owner"`
}

func (g *Gate) Personal(next httpapi.Handler) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		caller, err := g.fromSession(r)
		if err != nil {
			return err
		}
		ctx := change.With(access.With(r.Context(), caller.Scope), change.Circumstances{IP: g.Proxies.ClientIP(r)})
		return next(w, r.WithContext(context.WithValue(ctx, sessionKey{}, caller.session)))
	}
}

func (g *Gate) mountTokens(r *httpapi.Group) {
	r.Get("/api-tokens", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.Query[tokenQuery](r)
		if err != nil {
			return err
		}
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		owner := ""
		if query.Owner != nil {
			owner = *query.Owner
		}
		found, err := listTokens(r.Context(), owner)
		if err != nil {
			return err
		}
		return httpapi.Paginate(w, page, found)
	})
	r.Post("/api-tokens", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[CreateTokenRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(createToken(r.Context(), request))
	})
	r.Get("/api-tokens/scopes", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(availableScopes(r.Context()))
	})
	r.Post("/api-tokens/{token_id}/revoke", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(revokeCredential(r.Context(), r.PathValue("token_id")))
	})
}

func (g *Gate) mountDevices(r *httpapi.Group) {
	r.Get("/devices", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(listDevices(r.Context()))
	})
	r.Post("/devices", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[CreateTokenRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(createDevice(r.Context(), request))
	})
	r.Post("/devices/{device_id}/pairing", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(renewPairing(r.Context(), r.PathValue("device_id")))
	})
	r.Post("/devices/{device_id}/revoke", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(revokeCredential(r.Context(), r.PathValue("device_id")))
	})
	r.Open(http.MethodPost, "/public/devices/pair", g.pair)
	r.Open(http.MethodPost, "/public/devices/forget", forgetDevice)
}

func (g *Gate) pair(w http.ResponseWriter, r *http.Request) error {
	request, err := httpapi.Body[PairDeviceRequest](w, r)
	if err != nil {
		return err
	}
	if err := requireAppHeader(r); err != nil {
		return err
	}
	client := g.Client(r)
	if err := pairingLimit.Check(r.Context(), client.Address(), "too many pairing attempts; wait a few minutes"); err != nil {
		return err
	}
	device, secret, err := pairDevice(change.With(r.Context(), change.Circumstances{IP: client.IP}), request.Code)
	if err != nil {
		return err
	}
	secure, err := organization.SecureCookies(r.Context())
	if err != nil {
		return err
	}
	kept := longestDeviceCookie
	if device.Expires != nil {
		kept = min(kept, time.Until(device.Expires.Time))
	}
	writeCookie(w, deviceCookie, secret, kept, secure)
	return httpapi.Answer(w, http.StatusOK, pairedDevice{device.ID, device.Name})
}

func forgetDevice(w http.ResponseWriter, r *http.Request) error {
	secure, err := organization.SecureCookies(r.Context())
	if err != nil {
		return err
	}
	writeCookie(w, deviceCookie, "", 0, secure)
	return httpapi.Empty(w)
}
