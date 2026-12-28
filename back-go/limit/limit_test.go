package limit

import (
	"testing"
	"time"
)

func TestDecide(t *testing.T) {
	limiter := Limiter{Limit: 10, Window: time.Minute}
	for _, example := range []struct {
		count     counter
		allowed   bool
		remaining int
		reset     time.Duration
	}{
		{counter{0, 1, 30000, 60000}, true, 9, 90 * time.Second},
		{counter{0, 10, 0, 60000}, true, 0, 66 * time.Second},
		{counter{0, 11, 30000, 60000}, false, 0, 36 * time.Second},
		{counter{20, 1, 30000, 60000}, false, 0, 3 * time.Second},
	} {
		decision, _ := limiter.decide(example.count)
		if decision.Allowed != example.allowed || decision.Remaining != example.remaining || decision.Reset != example.reset {
			t.Errorf("%+v: got %+v", example, decision)
		}
	}
}
