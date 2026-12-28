package module

import "testing"

func TestWindowsStayWithinThePageLimits(t *testing.T) {
	number := func(value uint64) *uint64 { return &value }
	cases := []struct {
		window        Window
		offset, limit int
	}{
		{Window{}, 0, 25},
		{Window{Page: number(3), PerPage: number(10)}, 20, 10},
		{Window{Page: number(0), PerPage: number(0)}, 0, 1},
		{Window{PerPage: number(1000)}, 0, 100},
	}
	for _, known := range cases {
		if offset, limit := known.window.Bounds(); offset != known.offset || limit != known.limit {
			t.Errorf("%+v: %d %d", known.window, offset, limit)
		}
	}
}
