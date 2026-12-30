package site

import (
	"context"
	"strings"

	"aphel/fault"
)

const (
	longestMoved       = 255
	longestSource      = 255
	longestDestination = 500
)

func recordMove(ctx context.Context, kind, field, old, to string) error {
	if old == "" || old == to || len(old) > longestMoved || len(to) > longestMoved {
		return nil
	}
	return saveRecordMove(ctx, kind, field, old, to)
}

func rootedPath(path string) string {
	if trimmed := strings.TrimRight(path, "/"); trimmed != "" {
		return trimmed
	}
	return "/"
}

func checkedSource(source string) (string, error) {
	source = strings.TrimSpace(source)
	invalid := func(message string) (string, error) { return "", fault.New(fault.Validation, "", message) }
	if !onSite(source) {
		return invalid("the old address starts with / (for example /old-page)")
	}
	if len(source) > longestSource || strings.ContainsFunc(source, blank) || strings.ContainsAny(source, "?#") {
		return invalid("the old address is a plain path, without spaces, ? or #")
	}
	for _, reserved := range []string{"/_aphel", "/api"} {
		if source == reserved || strings.HasPrefix(source, reserved+"/") {
			return invalid("the old address is reserved by the system")
		}
	}
	return rootedPath(source), nil
}

func checkedDestination(destination, source string) (string, error) {
	destination = strings.TrimSpace(destination)
	external := strings.HasPrefix(destination, "https://") || strings.HasPrefix(destination, "http://")
	if !onSite(destination) && !external || len(destination) > longestDestination || strings.ContainsFunc(destination, blank) {
		return "", fault.New(fault.Validation, "", "the target is a site path (for example /blog) or a full address starting with https://")
	}
	if destination == source {
		return "", fault.New(fault.Validation, "", "the target must differ from the old address")
	}
	return destination, nil
}
