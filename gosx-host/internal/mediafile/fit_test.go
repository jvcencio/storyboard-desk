package mediafile

import (
	"math"
	"testing"
)

func TestVisibleGap(t *testing.T) {
	for _, v := range []struct {
		target, available float64
		want              bool
	}{
		{6.584, 158.0 / 24, false}, {2.542, 61.0 / 24, false},
		{3, 2.999001, false}, {3, 2.999, true}, {3, 3, false},
		{3, 4, false}, {3, 3 - 1.0/24, true},
	} {
		if VisibleGap(v.target-v.available) != v.want {
			t.Errorf("target %.9f available %.9f", v.target, v.available)
		}
	}
}

func TestFit(t *testing.T) {
	for _, tc := range []struct{ in, duration, target, start, end float64 }{
		{.375, 4, 3, .375, 3.375}, {2, 4, 3, 1, 4}, {.1, .3, .2, .1, .3}, {.4, 3, 3, 0, 3},
	} {
		if a, b, ok := Fit(tc.in, tc.duration, tc.target); !ok || a != tc.start || b != tc.end {
			t.Fatal(tc, a, b, ok)
		}
	}
	for _, tc := range [][3]float64{{-1, 4, 3}, {4, 4, 3}, {0, 0, 3}, {0, 4, 5}, {0, 4, 0}, {math.NaN(), 4, 3}, {0, math.Inf(1), 3}, {0, 4, math.NaN()}} {
		if _, _, ok := Fit(tc[0], tc[1], tc[2]); ok {
			t.Fatal(tc)
		}
	}
}
