package manifest

import "strings"

type RouteAudience int

const (
	Private RouteAudience = iota
	Public
	OfSite
)

func (r *Route) Audience() RouteAudience {
	switch {
	case r.Site:
		return OfSite
	case r.Public:
		return Public
	}
	return Private
}

func (m *Manifest) Route(audience RouteAudience, method, path string) (*Route, map[string]any) {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	for index := range m.Routes {
		route := &m.Routes[index]
		if route.Method != method || route.Audience() != audience {
			continue
		}
		if parameters, ok := route.match(segments); ok {
			return route, parameters
		}
	}
	return nil, nil
}

func (r *Route) match(segments []string) (map[string]any, bool) {
	pattern := strings.Split(strings.Trim(r.Path, "/"), "/")
	if len(pattern) != len(segments) {
		return nil, false
	}
	parameters := map[string]any{}
	for index, expected := range pattern {
		name, opened := strings.CutPrefix(expected, "{")
		name, closed := strings.CutSuffix(name, "}")
		switch {
		case opened && closed:
			parameters[name] = segments[index]
		case expected != segments[index]:
			return nil, false
		}
	}
	return parameters, true
}
