package wasm_runtime

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/identity"
	"aphel/limit"
	"aphel/module"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/guest"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/setup"
	"aphel/payload"
)

const (
	codeNotFound      = "plugin_not_found"
	codeRouteNotFound = "plugin_route_not_found"
	largestDecoded    = 4 << 20
	largestTaken      = 10 << 20
	unknownAddress    = "unknown"
	tooManyRequests   = "muitas requisições em sequência; aguarde um pouco e tente novamente"
	apiPrefix         = "/api/v1"
)

var (
	perAddress = limit.Limiter{Scope: "wasm_runtime.public_per_address", Limit: 60, Window: time.Minute}
	perPlugin  = limit.Limiter{Scope: "wasm_runtime.public_per_plugin", Limit: 600, Window: time.Minute}

	methods         = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
	withheldHeaders = []string{"authorization", "cookie", "proxy-authorization"}
	answerHeaders   = []string{"cache-control", "etag", "last-modified", "location", "vary", "content-language"}
)

type visit struct {
	plugin   string
	path     string
	audience manifest.RouteAudience
	customer *site.Customer
	largest  int64
}

func dispatchRoutes(r *httpapi.Group) {
	for _, method := range methods {
		r.Open(method, "/p/{key}/{*path}", r.Member(func(w http.ResponseWriter, r *http.Request) error {
			return serve(w, r, &visit{plugin: r.PathValue("key"), path: r.PathValue("path"), audience: manifest.Private, largest: httpapi.LargestBody})
		}))
		r.Open(method, "/public/p/{key}/{*path}", func(w http.ResponseWriter, r *http.Request) error {
			key := r.PathValue("key")
			if err := checkLimits(r.Context(), key, identity.ClientOf(r.Context()).IP); err != nil {
				return err
			}
			return serve(w, r, &visit{plugin: key, path: r.PathValue("path"), audience: manifest.Public, largest: httpapi.LargestBody})
		})
	}
}

func checkLimits(ctx context.Context, key string, address *string) error {
	from := unknownAddress
	if address != nil {
		from = *address
	}
	if err := perAddress.Check(ctx, key+":"+from, tooManyRequests); err != nil {
		return err
	}
	return perPlugin.Check(ctx, key, tooManyRequests)
}

func serve(w http.ResponseWriter, r *http.Request, wanted *visit) error {
	plugin, err := catalog.Enabled(r.Context(), wanted.plugin)
	if err != nil {
		return err
	}
	if plugin == nil {
		return fault.Newf(fault.NotFound, codeNotFound, "the plugin %s is not installed or is disabled", wanted.plugin)
	}
	route, parameters := plugin.Manifest.Route(wanted.audience, r.Method, wanted.path)
	if route == nil {
		return fault.Newf(fault.NotFound, codeRouteNotFound, "the plugin %s has no route %s /%s", wanted.plugin, r.Method, wanted.path)
	}
	ctx, request := r.Context(), &guest.Request{Method: r.Method, Path: "/" + wanted.path, Route: route.Path, Query: queryPairs(r.URL.RawQuery)}
	forwarded := route.ForwardHeaders
	if wanted.audience == manifest.Private {
		scope, err := access.From(ctx)
		if err != nil {
			return err
		}
		if route.Permission != nil {
			if err := scope.Require(access.Permission(*route.Permission)); err != nil {
				return err
			}
		}
		request.Actor, forwarded = guest.ActorIn(scope), nil
	} else {
		ctx, request.Actor = access.With(ctx, access.System()), guest.Anonymous
	}
	request.Headers = headerPairs(r, forwarded)
	if request.Raw, request.Body, err = bodyOf(w, r, wanted.largest); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(parameters)) {
		value, _ := parameters[name].(string)
		request.Params = append(request.Params, guest.Pair{name, value})
	}
	if known := wanted.customer; known != nil {
		request.Customer = &guest.Customer{ID: known.ID, Email: known.Email, Name: known.Name, Verified: known.Verified}
	}
	scope, err := guest.ScopeFor(ctx, plugin)
	if err != nil {
		return err
	}
	response, raw, err := guest.OnRoute(access.With(ctx, scope), plugin, request)
	if err != nil {
		return err
	}
	return answer(w, response, raw, wanted.customer != nil)
}

func bodyOf(w http.ResponseWriter, r *http.Request, largest int64) (content []byte, text string, err error) {
	if content, err = httpapi.ReadAll(w, r, largest); err != nil {
		return nil, "", err
	}
	if len(content) > 0 && strings.EqualFold(strings.TrimSpace(r.Header.Get("Content-Encoding")), "gzip") {
		if content, err = inflated(content); err != nil {
			return nil, "", err
		}
	}
	if len(content) == 0 {
		return content, "null", nil
	}
	written, valid := normalized(content)
	if !valid {
		return nil, "", fault.New(fault.Validation, "", "the body must be JSON")
	}
	return content, string(written), nil
}

func inflated(content []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(content))
	if err == nil {
		content, err = io.ReadAll(io.LimitReader(reader, largestDecoded+1))
	}
	if err != nil {
		return nil, fault.New(fault.Validation, "", "the gzip body is invalid")
	}
	if len(content) > largestDecoded {
		return nil, fault.New(fault.Validation, "", "the decoded body is too large")
	}
	return content, nil
}

func normalized(content []byte) (written json.RawMessage, valid bool) {
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil {
		return json.RawMessage("null"), false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return json.RawMessage("null"), false
	}
	written, err := payload.Encode(value)
	return written, err == nil
}

func queryPairs(query string) []guest.Pair {
	pairs := []guest.Pair{}
	decoded := func(text string) string {
		if known, err := url.QueryUnescape(text); err == nil {
			return known
		}
		return strings.ReplaceAll(text, "+", " ")
	}
	for part := range strings.SplitSeq(query, "&") {
		if part != "" {
			name, value, _ := strings.Cut(part, "=")
			pairs = append(pairs, guest.Pair{decoded(name), decoded(value)})
		}
	}
	return pairs
}

func headerPairs(r *http.Request, forwarded []string) []guest.Pair {
	pairs := []guest.Pair{{"host", r.Host}}
	for _, canonical := range slices.Sorted(maps.Keys(r.Header)) {
		name := strings.ToLower(canonical)
		if slices.Contains(withheldHeaders, name) && !slices.ContainsFunc(forwarded, func(allowed string) bool { return strings.EqualFold(allowed, name) }) {
			continue
		}
		for _, value := range r.Header[canonical] {
			if !strings.ContainsFunc(value, func(letter rune) bool { return letter != '\t' && (letter < ' ' || letter > '~') }) {
				pairs = append(pairs, guest.Pair{name, value})
			}
		}
	}
	return pairs
}

func answer(w http.ResponseWriter, response *guest.Response, raw *guest.RawBody, personal bool) error {
	status := response.Status
	if status < http.StatusOK || status > 999 {
		status = http.StatusOK
	}
	headers := w.Header()
	headers.Set("Cache-Control", "private, no-store")
	for _, declared := range response.Headers {
		name, value := strings.ToLower(declared[0]), declared[1]
		outside := name == "location" && (!strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//"))
		if slices.Contains(answerHeaders, name) && !outside && !(personal && name == "cache-control") {
			headers.Set(name, value)
		}
	}
	if raw != nil {
		headers.Set("Content-Type", raw.ContentType)
		headers.Set("X-Content-Type-Options", "nosniff")
		if raw.Name != "" {
			headers.Set("Content-Disposition", `attachment; filename="`+raw.Name+`"`)
		}
		w.WriteHeader(status)
		_, _ = w.Write(raw.Content)
		return nil
	}
	if status == http.StatusNoContent || status == http.StatusNotModified {
		w.WriteHeader(status)
		return nil
	}
	written, _ := normalized([]byte(response.Body))
	return httpapi.JSON(w, status, written)
}

func aliased(r *http.Request, key string) (httpapi.Handler, error) {
	path, within := strings.CutPrefix(r.URL.Path, apiPrefix)
	if !within {
		return nil, nil
	}
	current, err := catalog.Current(r.Context())
	if err != nil {
		return nil, nil
	}
	app, err := module.From(r.Context())
	if err != nil {
		return nil, err
	}
	for _, plugin := range current.Plugins {
		target, known := aliasOf(plugin.Manifest, path)
		if known && slices.Contains(setup.HeldModules(app, plugin.Manifest), key) {
			return func(w http.ResponseWriter, r *http.Request) error {
				return serve(w, r, &visit{plugin: plugin.Key, path: strings.TrimLeft(target, "/"), audience: manifest.Private, largest: largestTaken})
			}, nil
		}
	}
	return nil, nil
}

func aliasOf(plugin *manifest.Manifest, path string) (string, bool) {
	for _, native := range slices.Sorted(maps.Keys(plugin.Aliases)) {
		rest, within := strings.CutPrefix(path, native)
		if within && (rest == "" || strings.HasPrefix(rest, "/")) {
			return plugin.Aliases[native] + rest, true
		}
	}
	return "", false
}

func siteAPI(w http.ResponseWriter, r *http.Request, call *site.Call) (handled bool, err error) {
	plugin, err := catalog.Enabled(r.Context(), call.Owner)
	if err != nil || plugin == nil || !slices.ContainsFunc(plugin.Manifest.Routes, func(route manifest.Route) bool { return route.Site }) {
		return false, err
	}
	if err := checkLimits(r.Context(), call.Owner, call.Client); err != nil {
		return true, err
	}
	return true, serve(w, r, &visit{
		plugin: call.Owner, path: strings.TrimLeft(call.Path, "/"), audience: manifest.OfSite, customer: call.Customer, largest: httpapi.LargestBody,
	})
}
