package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

type Handler func(http.ResponseWriter, *http.Request) error

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := h(w, r); err != nil {
		Fail(w, r, err)
	}
}

type Router struct {
	root     node
	fallback http.Handler
}

type node struct {
	static   map[string]*node
	variable *node
	rest     *node
	methods  map[string]*endpoint
}

type endpoint struct {
	names   []string
	handler http.Handler
}

func NewRouter(fallback http.Handler) *Router { return &Router{fallback: fallback} }

func (r *Router) Handle(method, pattern string, handler http.Handler) {
	current := &r.root
	var names []string
	for segment := range strings.SplitSeq(strings.TrimPrefix(pattern, "/"), "/") {
		name, dynamic := strings.CutPrefix(segment, "{")
		if !dynamic {
			current = current.child(segment)
			continue
		}
		name = strings.TrimSuffix(name, "}")
		branch := &current.variable
		if strings.HasPrefix(name, "*") {
			branch, name = &current.rest, name[1:]
		}
		if *branch == nil {
			*branch = &node{}
		}
		current = *branch
		names = append(names, name)
	}
	if current.methods == nil {
		current.methods = map[string]*endpoint{}
	}
	if current.methods[method] != nil {
		panic(fmt.Sprintf("route %s %s is declared twice", method, pattern))
	}
	current.methods[method] = &endpoint{names: names, handler: handler}
}

func (r *Router) Patterns() map[string][]string {
	found := map[string][]string{}
	r.root.collect("", found)
	return found
}

func (n *node) collect(path string, found map[string][]string) {
	for method, known := range n.methods {
		named := path
		for _, name := range known.names {
			named = strings.Replace(named, "{}", "{"+name+"}", 1)
		}
		found[named] = append(found[named], method)
	}
	for segment, next := range n.static {
		next.collect(path+"/"+segment, found)
	}
	for _, next := range []*node{n.variable, n.rest} {
		if next != nil {
			next.collect(path+"/{}", found)
		}
	}
}

func (n *node) child(segment string) *node {
	if n.static == nil {
		n.static = map[string]*node{}
	}
	if n.static[segment] == nil {
		n.static[segment] = &node{}
	}
	return n.static[segment]
}

func (n *node) find(segments, values []string) (*node, []string) {
	if len(segments) == 0 {
		if n.methods == nil {
			return nil, nil
		}
		return n, values
	}
	if next := n.static[segments[0]]; next != nil {
		if found, matched := next.find(segments[1:], values); found != nil {
			return found, matched
		}
	}
	if n.variable != nil && segments[0] != "" {
		if found, matched := n.variable.find(segments[1:], append(slices.Clip(values), segments[0])); found != nil {
			return found, matched
		}
	}
	if n.rest != nil && (len(segments) > 1 || segments[0] != "") {
		return n.rest, append(slices.Clip(values), strings.Join(segments, "/"))
	}
	return nil, nil
}

func (r *Router) ServeHTTP(w http.ResponseWriter, request *http.Request) {
	segments := strings.Split(strings.TrimPrefix(request.URL.EscapedPath(), "/"), "/")
	found, values := r.root.find(segments, nil)
	if found == nil {
		r.fallback.ServeHTTP(w, request)
		return
	}
	target := found.methods[request.Method]
	if target == nil && request.Method == http.MethodHead {
		target = found.methods[http.MethodGet]
	}
	if target == nil {
		w.Header().Set("Allow", found.allowed())
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	for index, name := range target.names {
		value, err := url.PathUnescape(values[index])
		if err != nil {
			http.Error(w, "Invalid URL", http.StatusBadRequest)
			return
		}
		request.SetPathValue(name, value)
	}
	target.handler.ServeHTTP(w, request)
}

func (n *node) allowed() string {
	var methods []string
	for method := range n.methods {
		methods = append(methods, method)
		if method == http.MethodGet && n.methods[http.MethodHead] == nil {
			methods = append(methods, http.MethodHead)
		}
	}
	slices.Sort(methods)
	return strings.Join(methods, ",")
}
