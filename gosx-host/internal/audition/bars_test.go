package audition

import "testing"

func TestBarGrid(t *testing.T) {
	g := BarGrid{1500, 8000, 4, 1}
	c, e := g.Markers(19500)
	if e != nil || len(c) != 6 || c[0].At != 1500 || c[5] != (Cue{16500, "Bar 6"}) {
		t.Fatal(c, e)
	}
	g.Every = 2
	c, e = g.Markers(19500)
	if e != nil || len(c) != 3 || c[2] != (Cue{13500, "Bar 5"}) {
		t.Fatal(c, e)
	}
	g = BarGrid{0, 12345, 3, 1}
	c, e = g.Markers(729000)
	if e != nil || len(c) != 500 || c[499].At != 727582 {
		t.Fatal(len(c), e)
	}
	if c, e = g.Markers(740000); e == nil || c != nil {
		t.Fatal(len(c), e)
	}
	for _, g := range []BarGrid{{-1, 8000, 4, 1}, {10000, 8000, 4, 1}, {0, 0, 4, 1}, {0, 8000, 0, 2}, {0, 8000, 4, 0}} {
		if _, e := g.Markers(10000); e == nil {
			t.Fatal(g)
		}
	}
	for _, beats := range []int{3, 4} {
		if bpm, ok := FourBarTempo(1500, 1500+int64(beats*3000), beats); !ok || bpm != 8000 {
			t.Fatal(bpm, ok)
		}
	}
	if _, ok := FourBarTempo(1500, 1750, 4); ok {
		t.Fatal("impossible tempo")
	}
}
