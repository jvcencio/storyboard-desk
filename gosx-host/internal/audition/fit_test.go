package audition

import (
	"slices"
	"strings"
	"testing"
)

const fitCSV = `cue,Master,Short,Close,Drift
duration_s,18,17,19.5,22
bpm,80,,80,74
key,C,,C,F
sections_s,0 6 12,0 5,0 7 7.5 13.5,0 11
"Start, verse",0,0,1.5,0
*Hook,6,6,7.5,6
Return,12,12,13.25,14`

func TestFitSheet(t *testing.T) {
	s, e := ReadFit([]byte("\ufeff" + fitCSV))
	if e != nil {
		t.Fatal(e)
	}
	shots := []Shot{{0, 6000, "1"}, {6000, 12000, "2"}, {12000, 18000, "3"}}
	r, e := s.Rank(shots, 250, false)
	if e != nil {
		t.Fatal(e)
	}
	if s.Labels[0] != "Start, verse" || s.Anchor != "Hook" || len(r) != 3 || r[0].Track.Name != "Close" || r[0].Offset != 1500 || r[0].Crossed != 1 || r[0].Hits != 3 || r[0].Worst != 250 || r[0].Boundaries != 2 || r[0].NewBoundaries != 3 || r[1].Short != 1000 || r[2].Extra != 4000 || r[2].Hits != 2 {
		t.Fatalf("%+v", r)
	}
	if _, err := s.Rank(shots[:2], 250, false); err == nil {
		t.Fatal("reference cue after picture")
	}
	r, e = s.Rank(shots, 249, false)
	if e != nil || r[0].Track.Name != "Short" || r[1].Hits != 2 {
		t.Fatal(e, r)
	}
}

func TestFitNegativeStart(t *testing.T) {
	s, e := ReadFit([]byte("cue,A,B\nduration_s,10,10\n*One,2,1\nTwo,4,3\nThree,6,5"))
	if e != nil {
		t.Fatal(e)
	}
	shots := []Shot{{0, 10000, "board"}}
	locked, _ := s.Rank(shots, 250, false)
	best, _ := s.Rank(shots, 250, true)
	if locked[0].Offset != -1000 || locked[0].Short != 1000 || locked[0].Hits != 3 || best[0].Offset != 0 || best[0].Hits != 0 {
		t.Fatal(locked, best)
	}
}

func TestFitBestStartAgainstExhaustiveSearch(t *testing.T) {
	shots := []Shot{{0, 10, "board"}}
	for x := int64(0); x < 14; x++ {
		for y := x + 1; y < 15; y++ {
			for z := y + 1; z < 16; z++ {
				s := FitSheet{Labels: []string{"a", "b", "c"}, Tracks: []FitTrack{{Duration: 10, Times: []int64{0, 4, 9}}, {Duration: 16, Times: []int64{x, y, z}}}}
				r, e := s.Rank(shots, 2, true)
				if e != nil {
					t.Fatal(e)
				}
				maxHits, minErr, want := -1, int64(0), int64(0)
				for start := int64(0); start <= 6; start++ {
					n, total := 0, int64(0)
					for j, at := range s.Tracks[1].Times {
						d := fitAbs(at - start - s.Tracks[0].Times[j])
						total += d
						if at >= start && at < start+10 && d <= 2 {
							n++
						}
					}
					if n > maxHits || n == maxHits && total < minErr {
						maxHits, minErr, want = n, total, start
					}
				}
				if r[0].Hits != maxHits || r[0].Total != minErr || r[0].Offset != want {
					t.Fatalf("%v got %+v want %d %d %d", s, r[0], maxHits, minErr, want)
				}
			}
		}
	}
}

func TestFitSession(t *testing.T) {
	f := sampleSession()
	raw, e := f.Encode()
	if e != nil {
		t.Fatal(e)
	}
	s, e := ReadFit(raw)
	if e != nil {
		t.Fatal(e)
	}
	rr, e := s.Rank([]Shot{{0, 19000, "1"}}, 250, false)
	if e != nil || s.Hash != f.A.SHA256 || rr[0].Offset != 1500 || !slices.Equal(rr[0].Deltas, []int64{0, 0, 0}) {
		t.Fatal(e, rr)
	}
	f.B.SHA256 = f.A.SHA256
	raw, _ = f.Encode()
	if _, err := ReadFit(raw); err == nil {
		t.Fatal("identical audio")
	}
}

func TestFitRejectsInvalidSheets(t *testing.T) {
	for _, swap := range [][2]string{
		{"Master", "short"}, {"duration_s", "Length"}, {"6,6,7.5", "6,,7.5"}, {"*Hook", "*bpm"}, {"Return", "Hook"}, {"Return", "*Return"}, {"13.25", "7.5"}, {"17,19.5", "12,19.5"}, {"22", "-1"}, {"80,,80", "NaN,,80"}, {"0 7 7.5", "0 7 7"}, {"key,C,,C,F", "suno_id,1,2,3,4"}, {"14", "0.1234"},
	} {
		if _, e := ReadFit([]byte(strings.Replace(fitCSV, swap[0], swap[1], 1))); e == nil {
			t.Errorf("accepted %q", swap)
		}
	}
}
