package site

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"aphel/change"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/modules/site/blocks"
)

const (
	largestBody         = 1 << 20
	largestCustomerBody = 12 << 20
	largestData         = 2 << 20
	islandCaching       = "public, max-age=300"
)

var scripts = map[string]string{"/interactions.js": hourly, "/islands.js": hourly, "/account.js": hourly, "/preview.js": "no-cache"}

func serveScript(w http.ResponseWriter, path string) bool {
	caching, known := scripts[path]
	if known {
		asset(w, scriptType, caching, []byte(themeFile(path[1:])))
	}
	return known
}

func serveIsland(w http.ResponseWriter, r *http.Request, rest string) {
	owner, file, whole := strings.Cut(rest, "/")
	name, script := strings.CutSuffix(file, ".js")
	if !whole || !script {
		notFound(w)
		return
	}
	content, known, err := fromContent(r.Context(), func(source site.Content) ([]byte, error) {
		return source.Island(r.Context(), owner, name)
	}, func(found []byte) bool { return found != nil })
	if err != nil {
		slog.WarnContext(r.Context(), "could not serve a site island", "error", err, "owner", owner, "name", name)
	}
	if !known {
		notFound(w)
		return
	}
	asset(w, scriptType, islandCaching, content)
}

func noRoute() error {
	return fault.New(fault.NotFound, "site_route_not_found", "this site route does not exist")
}

func forward(w http.ResponseWriter, r *http.Request, call *site.Call) error {
	handlers, err := module.Extensions[site.API](r.Context())
	if err != nil {
		return err
	}
	for _, handle := range handlers {
		if handled, err := handle(w, r, call); err != nil || handled {
			return err
		}
	}
	return noRoute()
}

func safeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

func serveAPI(w http.ResponseWriter, r *http.Request, rest string) {
	owner, path, whole := strings.Cut(rest, "/")
	if !whole {
		httpapi.Fail(w, r, noRoute())
		return
	}
	if !safeMethod(r.Method) && r.Header.Get(site.APIHeader) != "1" {
		httpapi.Fail(w, r, fault.New(fault.Forbidden, "site_request_forbidden", "site requests that change data must be sent by the site scripts"))
		return
	}
	customer, largest := signedIn(r), int64(largestBody)
	if customer != nil {
		largest = largestCustomerBody
	}
	content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, largest))
	if err != nil {
		plainText(w, http.StatusRequestEntityTooLarge, "the request body is too large")
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(content))
	call := &site.Call{Owner: owner, Path: "/" + path, Client: change.From(r.Context()).IP, Customer: customer}
	if err := forward(w, r, call); err != nil {
		httpapi.Fail(w, r, err)
	}
}

type captured struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (c *captured) Header() http.Header { return c.header }

func (c *captured) WriteHeader(status int) {
	if c.status == 0 {
		c.status = status
	}
}

func (c *captured) Write(content []byte) (int, error) {
	c.WriteHeader(http.StatusOK)
	return c.body.Write(content)
}

func pageData(ctx context.Context, owner, path string, customer *site.Customer) (any, bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, path, http.NoBody)
	if err != nil {
		return nil, false, err
	}
	answer := &captured{header: http.Header{}}
	if err := forward(answer, request, &site.Call{Owner: owner, Path: path, Customer: customer}); err != nil {
		httpapi.Fail(answer, request, err)
	}
	failed := func(problem string) (any, bool, error) {
		return nil, false, fault.New(fault.Internal, "", "the data route "+path+" "+problem)
	}
	switch {
	case answer.status == http.StatusNotFound:
		return nil, false, nil
	case answer.status < 200 || answer.status > 299:
		return failed(fmt.Sprintf("of %s answered %d", owner, answer.status))
	case answer.body.Len() > largestData:
		return failed("answered too much")
	}
	value, err := blocks.Decode(answer.body.String())
	if err != nil {
		return failed("did not answer JSON")
	}
	return value, true, nil
}
