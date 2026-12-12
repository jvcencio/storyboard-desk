package audition

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDraftTimings(t *testing.T) {
	cues := []Cue{{0, "First line"}, {1250, "Echo"}, {3625, "Chorus"}, {15000, "Outro"}, {15620, "End"}}
	d, e := DraftBoard(16000, 3000, cues, "9:16", true)
	if e != nil || len(d.Shots) != 3 || d.Shots[0].Title != "First line" || d.Shots[1].Title != "Chorus" || d.Shots[1].Start != 3625 || !strings.Contains(d.Shots[0].Sound, "1.250 s · Echo") || !strings.Contains(d.Shots[2].Sound, "15.620 s · End") {
		t.Fatal(d, e)
	}
	for _, min := range []int64{1000, 3000, 5000} {
		for length := int64(16000); length <= 124000; length += 313 {
			d, e := DraftBoard(length, min, cues, "1:1", false)
			if e != nil {
				t.Fatal(e)
			}
			var elapsed int64
			for _, s := range d.Shots {
				ms := Millis(s.Duration)
				if s.Start != elapsed || ms < min || ms > 10000 || s.Sound != "" {
					t.Fatalf("unexpected shot for %d: %+v", length, s)
				}
				elapsed += ms
			}
			if elapsed != length {
				t.Fatalf("%d ms became %d", length, elapsed)
			}
		}
	}
	d, e = DraftBoard(16000, 1000, cues, "16:9", false)
	raw, err := json.Marshal(d.Template())
	if err != nil || e != nil || !strings.Contains(string(raw), "storyboard-project-v1") || strings.Contains(string(raw), "Chorus") {
		t.Fatal(e, err, string(raw))
	}
	for _, bad := range [][]Cue{nil, {{-1, "x"}}, {{1000, "x"}, {1000, "y"}}, {{20000, "x"}}, {{0, strings.Repeat("a", 12001)}}} {
		if _, e = DraftBoard(19000, 1000, bad, "16:9", true); e == nil {
			t.Fatal("invalid cues accepted")
		}
	}
	if _, e = DraftBoard(6000001, 1000, cues, "16:9", false); e == nil {
		t.Fatal("oversized draft accepted")
	}
}
