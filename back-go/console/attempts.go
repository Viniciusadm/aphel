package console

import (
	"sync"
	"time"

	"aphel/fault"
)

const (
	signInWindow   = time.Minute
	largestTracked = 10_000
)

var signInLimit = 10

type attempts struct {
	mutex sync.Mutex
	hits  map[string][]time.Time
}

func (a *attempts) admit(key string, now time.Time) error {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.hits == nil {
		a.hits = map[string][]time.Time{}
	}
	if len(a.hits) >= largestTracked {
		for known, moments := range a.hits {
			if now.Sub(moments[len(moments)-1]) >= signInWindow {
				delete(a.hits, known)
			}
		}
	}
	recent := a.hits[key]
	for len(recent) > 0 && now.Sub(recent[0]) >= signInWindow {
		recent = recent[1:]
	}
	if len(recent) >= signInLimit {
		return fault.Limited("too many sign-in attempts; wait a minute", signInWindow-now.Sub(recent[0]), &signInLimit)
	}
	a.hits[key] = append(recent, now)
	return nil
}
