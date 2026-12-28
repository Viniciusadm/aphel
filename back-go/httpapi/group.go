package httpapi

import "net/http"

const apiPrefix = "/api/v1"

type Guard func(Handler) Handler

type Group struct {
	router *Router
	prefix string
	wrap   Guard
	member Guard
}

func NewGroup(router *Router, member Guard) *Group {
	return &Group{router: router, prefix: apiPrefix, member: member, wrap: func(next Handler) Handler { return next }}
}

func (g *Group) Under(prefix string) *Group {
	return &Group{router: g.router, prefix: prefix, member: g.member, wrap: g.wrap}
}

func (g *Group) Through(guard Guard) *Group {
	outer := g.wrap
	return &Group{router: g.router, prefix: g.prefix, member: g.member, wrap: func(next Handler) Handler { return outer(guard(next)) }}
}

func (g *Group) As(member Guard) *Group {
	return &Group{router: g.router, prefix: g.prefix, member: member, wrap: g.wrap}
}

func (g *Group) Open(method, path string, handler Handler) {
	g.router.Handle(method, g.prefix+path, g.wrap(handler))
}

func (g *Group) Get(path string, handler Handler)  { g.Open(http.MethodGet, path, g.member(handler)) }
func (g *Group) Post(path string, handler Handler) { g.Open(http.MethodPost, path, g.member(handler)) }
func (g *Group) Put(path string, handler Handler)  { g.Open(http.MethodPut, path, g.member(handler)) }
func (g *Group) Patch(path string, handler Handler) {
	g.Open(http.MethodPatch, path, g.member(handler))
}
func (g *Group) Delete(path string, handler Handler) {
	g.Open(http.MethodDelete, path, g.member(handler))
}
