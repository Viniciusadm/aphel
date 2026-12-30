package clock

import (
	"strings"
	"time"
)

func Zone(written string) (*time.Location, bool) {
	name := strings.TrimSpace(written)
	if name == "" || strings.EqualFold(name, "local") {
		return nil, false
	}
	zone, err := time.LoadLocation(name)
	return zone, err == nil
}
